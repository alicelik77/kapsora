package application_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/celikbros/kapsora/internal/document/application"
	documentpg "github.com/celikbros/kapsora/internal/document/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/identity"
	"github.com/celikbros/kapsora/internal/platform/objectstore"
)

type failOnceRemoveStore struct {
	objectstore.Store
	fail bool
}

type blockingSecureRemoveStore struct {
	objectstore.Store
	started, release chan struct{}
}

func (s *blockingSecureRemoveStore) Remove(ctx context.Context, bucket, key string) error {
	if bucket == "secure" {
		close(s.started)
		select {
		case <-s.release:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return s.Store.Remove(ctx, bucket, key)
}

func (s *failOnceRemoveStore) Remove(ctx context.Context, bucket, key string) error {
	if s.fail {
		s.fail = false
		return errors.New("injected remove failure")
	}
	return s.Store.Remove(ctx, bucket, key)
}

func TestPersonHoldCoversOwnedBytesAndScopedReplay(t *testing.T) {
	f := newFixture(t)
	person := uuid.New()
	f.h.AdminExec(`INSERT INTO party.person(tenant_id,id,first_name,last_name,normalized_name)
		VALUES($1,$2,'Held','Person','held person')`, f.tenant, person)
	f.h.AdminExec(`INSERT INTO party.membership_type(tenant_id,code,display_name)
		VALUES($1,'HOLD_TEST','Hold Test')`, f.tenant)
	f.h.AdminExec(`INSERT INTO party.sponsor_membership
		(tenant_id,person_id,sponsor_tenant_organization_id,membership_type,valid_period)
		VALUES($1,$2,$3,'HOLD_TEST',daterange(current_date,NULL,'[)'))`, f.tenant, person, f.organization)
	member := f.rc()
	member.App = identity.AppMember
	member.PersonID = uuid.NullUUID{UUID: person, Valid: true}
	for permission := range member.PermissionScopes {
		member.PermissionScopes[permission] = []identity.Scope{{Type: identity.ScopePerson,
			ID: uuid.NullUUID{UUID: person, Valid: true}}}
	}
	doc := f.upload(t, member, []byte("held person bytes"), application.NewUploadInput{})
	if _, err := f.svc.ScanObject(t.Context(), f.tenant, doc.Object.ID); err != nil {
		t.Fatal(err)
	}
	owner := f.scopedRC(f.organization)
	if _, err := f.svc.PutLegalHold(t.Context(), owner, application.NewLegalHoldInput{
		PersonID: &person, Reason: "association is not whole-person authority",
	}); !errors.Is(err, application.ErrObjectNotFound) {
		t.Fatalf("associated organization person place = %v", err)
	}
	hold, err := f.svc.PutLegalHold(t.Context(), f.rc(), application.NewLegalHoldInput{
		PersonID: &person, Reason: "retention test",
	})
	if err != nil {
		t.Fatalf("place tenant person hold: %v", err)
	}
	foreign := f.scopedRC(f.other)
	if _, err := f.svc.PutLegalHold(t.Context(), foreign, application.NewLegalHoldInput{
		PersonID: &person, Reason: "foreign",
	}); !errors.Is(err, application.ErrObjectNotFound) {
		t.Fatalf("foreign person place = %v", err)
	}
	if _, err := f.svc.StoredReceiptLegalHold(t.Context(), foreign, hold.ID); !errors.Is(err, application.ErrHoldNotFound) {
		t.Fatalf("foreign receipt = %v", err)
	}
	if _, err := f.svc.StoredReceiptLegalHold(t.Context(), owner, hold.ID); !errors.Is(err, application.ErrHoldNotFound) {
		t.Fatalf("associated organization receipt = %v", err)
	}
	if _, err := f.svc.ReleaseLegalHold(t.Context(), foreign, hold.ID, hold.RowVersion); !errors.Is(err, application.ErrHoldNotFound) {
		t.Fatalf("foreign release = %v", err)
	}
	report, err := f.svc.PurgeExpired(t.Context(), time.Now().Add(time.Minute), 100)
	if err != nil || report.Held != 1 || report.Purged != 0 || !f.exists(t, f.secure, doc.Object.ObjectKey) {
		t.Fatalf("held person purge = %+v, %v", report, err)
	}
	if _, err := f.svc.ReleaseLegalHold(t.Context(), f.rc(), hold.ID, hold.RowVersion); err != nil {
		t.Fatal(err)
	}
	report, err = f.svc.PurgeExpired(t.Context(), time.Now().Add(time.Minute), 100)
	if err != nil || report.Purged != 1 || f.exists(t, f.secure, doc.Object.ObjectKey) {
		t.Fatalf("released person purge = %+v, %v", report, err)
	}
}

func TestOrganizationAggregateHoldUsesPersistedProviderAndReplay(t *testing.T) {
	f := newFixture(t)
	exportID := uuid.New()
	f.h.AdminExec(`INSERT INTO report.export
		(id,tenant_id,kind,provider_organization_id,requested_by,expires_at,watermark)
		VALUES($1,$2,'CLAIMS',$3,$4,$5,$6)`, exportID, f.tenant,
		f.organization, f.actor, time.Now().Add(time.Hour), "HOLD TEST "+exportID.String())
	owner, foreign := f.scopedRC(f.organization), f.scopedRC(f.other)
	if _, err := f.svc.PutLegalHold(t.Context(), foreign, application.NewLegalHoldInput{
		AggregateType: "EXPORT", AggregateID: &exportID, Reason: "foreign export",
	}); !errors.Is(err, application.ErrObjectNotFound) {
		t.Fatalf("foreign export hold = %v", err)
	}
	hold, err := f.svc.PutLegalHold(t.Context(), owner, application.NewLegalHoldInput{
		AggregateType: "EXPORT", AggregateID: &exportID, Reason: "own export",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.StoredReceiptLegalHold(t.Context(), foreign, hold.ID); !errors.Is(err, application.ErrHoldNotFound) {
		t.Fatalf("foreign export receipt = %v", err)
	}
	if _, err := f.svc.ReleaseLegalHold(t.Context(), foreign, hold.ID, 99); !errors.Is(err, application.ErrHoldNotFound) {
		t.Fatalf("foreign export release = %v", err)
	}
	if _, err := f.svc.ReleaseLegalHold(t.Context(), owner, hold.ID, hold.RowVersion); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.StoredReceiptLegalHold(t.Context(), owner, hold.ID); err != nil {
		t.Fatalf("released hold receipt: %v", err)
	}
	unknown := uuid.New()
	if _, err := f.svc.PutLegalHold(t.Context(), owner, application.NewLegalHoldInput{
		AggregateType: "UNKNOWN", AggregateID: &unknown, Reason: "unsupported",
	}); !errors.Is(err, application.ErrObjectNotFound) {
		t.Fatalf("unsupported scoped aggregate = %v", err)
	}
}

func TestHeldAliasKeepsCanonicalBytes(t *testing.T) {
	f := newFixture(t)
	rc := f.rc()
	canonical := f.upload(t, rc, []byte("one physical copy, two logical owners"), application.NewUploadInput{})
	if _, err := f.svc.ScanObject(t.Context(), f.tenant, canonical.Object.ID); err != nil {
		t.Fatal(err)
	}
	canonicalObject := f.fetch(t, canonical.Object.ID)
	alias := uuid.New()
	f.h.AdminExec(`INSERT INTO document.object
		(id,tenant_id,object_key,bucket,classification,original_filename,content_type,
		 byte_size,sha256,scan_status,duplicate_of_object_id)
		VALUES($1,$2,$3,'secure','INTERNAL','alias.pdf','application/pdf',
		 $4,$5,'CLEAN',$6)`, alias, f.tenant, canonicalObject.ObjectKey,
		*canonicalObject.ByteSize, canonicalObject.SHA256, canonicalObject.ID)
	hold, err := f.svc.PutLegalHold(t.Context(), rc, application.NewLegalHoldInput{
		ObjectID: &alias, Reason: "alias held",
	})
	if err != nil {
		t.Fatal(err)
	}
	report, err := f.svc.PurgeExpired(t.Context(), time.Now().Add(time.Minute), 100)
	if err != nil || report.Held != 1 || f.fetch(t, canonicalObject.ID).PurgedAt != nil || !f.exists(t, f.secure, canonicalObject.ObjectKey) {
		t.Fatalf("held alias purge = %+v, %v", report, err)
	}
	if _, err := f.svc.ReleaseLegalHold(t.Context(), rc, hold.ID, hold.RowVersion); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := f.svc.PurgeExpired(t.Context(), time.Now().Add(time.Minute), 100); err != nil {
			t.Fatal(err)
		}
	}
	if f.fetch(t, canonicalObject.ID).PurgedAt == nil || f.fetch(t, alias).PurgedAt == nil ||
		f.exists(t, f.secure, canonicalObject.ObjectKey) {
		t.Fatal("released alias and canonical were not both purged")
	}
}

func TestHeldAggregateCannotBeUnlinked(t *testing.T) {
	f := newFixture(t)
	rc := f.rc()
	doc := f.upload(t, rc, []byte("held aggregate link"), application.NewUploadInput{})
	if _, err := f.svc.ScanObject(t.Context(), f.tenant, doc.Object.ID); err != nil {
		t.Fatal(err)
	}
	aggregate := uuid.New()
	link, err := f.svc.LinkDocument(t.Context(), rc, doc.Object.ID, application.NewLinkInput{
		AggregateType: "SERVICE_REQUEST", AggregateID: aggregate, DocumentTypeCode: "INVOICE",
	})
	if err != nil {
		t.Fatal(err)
	}
	hold, err := f.svc.PutLegalHold(t.Context(), rc, application.NewLegalHoldInput{
		AggregateType: "SERVICE_REQUEST", AggregateID: &aggregate, Reason: "link integrity",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.svc.UnlinkDocument(t.Context(), rc, doc.Object.ID, link.ID); !errors.Is(err, application.ErrLegalHold) {
		t.Fatalf("unlink under aggregate hold = %v", err)
	}
	if _, err := f.svc.ReleaseLegalHold(t.Context(), rc, hold.ID, hold.RowVersion); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.UnlinkDocument(t.Context(), rc, doc.Object.ID, link.ID); err != nil {
		t.Fatalf("unlink after release: %v", err)
	}
}

func TestHeldObjectOrPersonLinkCannotBeUnlinked(t *testing.T) {
	for _, target := range []string{"object", "person"} {
		t.Run(target, func(t *testing.T) {
			f := newFixture(t)
			rc := f.rc()
			var person uuid.UUID
			var uploader = rc
			if target == "person" {
				person = uuid.New()
				f.h.AdminExec(`INSERT INTO party.person(tenant_id,id,first_name,last_name,normalized_name)
					VALUES($1,$2,'Held','Link','held link')`, f.tenant, person)
				uploader.App = identity.AppMember
				uploader.PersonID = uuid.NullUUID{UUID: person, Valid: true}
				uploader.PermissionScopes = make(map[string][]identity.Scope, len(rc.PermissionScopes))
				for permission := range rc.PermissionScopes {
					uploader.PermissionScopes[permission] = []identity.Scope{{Type: identity.ScopePerson,
						ID: uuid.NullUUID{UUID: person, Valid: true}}}
				}
			}
			doc := f.upload(t, uploader, []byte("held "+target+" link"), application.NewUploadInput{})
			if _, err := f.svc.ScanObject(t.Context(), f.tenant, doc.Object.ID); err != nil {
				t.Fatal(err)
			}
			var linkID uuid.UUID
			if target == "person" {
				if err := f.h.Admin.QueryRow(t.Context(), `INSERT INTO document.link
					(tenant_id,object_id,aggregate_type,aggregate_id,document_type_code)
					VALUES($1,$2,'SERVICE_REQUEST',$3,'INVOICE') RETURNING id`,
					f.tenant, doc.Object.ID, uuid.New()).Scan(&linkID); err != nil {
					t.Fatal(err)
				}
			} else {
				link, err := f.svc.LinkDocument(t.Context(), rc, doc.Object.ID, application.NewLinkInput{
					AggregateType: "SERVICE_REQUEST", AggregateID: uuid.New(), DocumentTypeCode: "INVOICE",
				})
				if err != nil {
					t.Fatal(err)
				}
				linkID = link.ID
			}
			holdInput := application.NewLegalHoldInput{Reason: "held link"}
			if target == "object" {
				holdInput.ObjectID = &doc.Object.ID
			} else {
				holdInput.PersonID = &person
			}
			hold, err := f.svc.PutLegalHold(t.Context(), rc, holdInput)
			if err != nil {
				t.Fatal(err)
			}
			unlink := func() error {
				if target == "person" {
					return f.h.AppTx(f.tenant, func(ctx context.Context, tx pgx.Tx) error {
						_, err := documentpg.New().DeleteLink(ctx, tx, f.tenant, doc.Object.ID, linkID)
						return err
					})
				}
				return f.svc.UnlinkDocument(t.Context(), rc, doc.Object.ID, linkID)
			}
			if err := unlink(); !errors.Is(err, application.ErrLegalHold) {
				t.Fatalf("unlink under %s hold = %v, want ErrLegalHold", target, err)
			}
			if _, err := f.svc.ReleaseLegalHold(t.Context(), rc, hold.ID, hold.RowVersion); err != nil {
				t.Fatal(err)
			}
			if err := unlink(); err != nil {
				t.Fatalf("unlink after release: %v", err)
			}
		})
	}
}

func TestRetainedProtectionEdgesKeepAggregateHoldCoverage(t *testing.T) {
	for _, tc := range []struct {
		name, aggregate, insert string
	}{
		{"report", "MEDICAL_REPORT", `INSERT INTO document.medical_report_protection(tenant_id,object_id,report_id) VALUES($1,$2,$3)`},
		{"invoice", "INVOICE", `INSERT INTO document.invoice_protection(tenant_id,object_id,invoice_id) VALUES($1,$2,$3)`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			doc := f.upload(t, f.rc(), []byte("retained "+tc.name+" edge"), application.NewUploadInput{})
			if _, err := f.svc.ScanObject(t.Context(), f.tenant, doc.Object.ID); err != nil {
				t.Fatal(err)
			}
			aggregate := uuid.New()
			f.h.AdminExec(tc.insert, f.tenant, doc.Object.ID, aggregate)
			hold, err := f.svc.PutLegalHold(t.Context(), f.rc(), application.NewLegalHoldInput{
				AggregateType: tc.aggregate, AggregateID: &aggregate, Reason: "retained edge",
			})
			if err != nil {
				t.Fatal(err)
			}
			report, err := f.svc.PurgeExpired(t.Context(), time.Now().Add(time.Minute), 100)
			var unpurged bool
			if qerr := f.h.Admin.QueryRow(t.Context(), `SELECT purged_at IS NULL FROM document.object
				WHERE tenant_id=$1 AND id=$2`, f.tenant, doc.Object.ID).Scan(&unpurged); qerr != nil {
				t.Fatal(qerr)
			}
			if err != nil || report.Held != 1 || !unpurged {
				t.Fatalf("held retained edge = %+v, %v", report, err)
			}
			if _, err := f.svc.ReleaseLegalHold(t.Context(), f.rc(), hold.ID, hold.RowVersion); err != nil {
				t.Fatal(err)
			}
			report, err = f.svc.PurgeExpired(t.Context(), time.Now().Add(time.Minute), 100)
			if err != nil || report.Purged != 1 {
				t.Fatalf("released retained edge = %+v, %v", report, err)
			}
		})
	}
}

func TestPurgeRemoveFailureRetainsRowForRetry(t *testing.T) {
	f := newBase(t)
	f.fake = newFakeScanner()
	f.scanner = f.fake
	store := &failOnceRemoveStore{Store: f.store}
	f.store = store
	f.build(t)
	doc := f.upload(t, f.rc(), []byte("retry physical removal"), application.NewUploadInput{})
	if _, err := f.svc.ScanObject(t.Context(), f.tenant, doc.Object.ID); err != nil {
		t.Fatal(err)
	}
	store.fail = true
	if _, err := f.svc.PurgeExpired(t.Context(), time.Now().Add(time.Minute), 100); err == nil {
		t.Fatal("purge unexpectedly succeeded when storage removal failed")
	}
	if f.fetch(t, doc.Object.ID).PurgedAt != nil || !f.exists(t, f.secure, doc.Object.ObjectKey) {
		t.Fatal("failed storage removal advanced the row or removed bytes")
	}
	var pending bool
	if err := f.h.Admin.QueryRow(t.Context(), `SELECT purge_pending_at IS NOT NULL
		FROM document.object WHERE tenant_id=$1 AND id=$2`, f.tenant, doc.Object.ID).Scan(&pending); err != nil || !pending {
		t.Fatalf("durable intent after remove failure = %t, %v", pending, err)
	}
	if _, err := f.svc.PutLegalHold(t.Context(), f.rc(), application.NewLegalHoldInput{
		ObjectID: &doc.Object.ID, Reason: "too late",
	}); !errors.Is(err, application.ErrObjectNotFound) {
		t.Fatalf("hold after purge intent = %v", err)
	}
	report, err := f.svc.PurgeExpired(t.Context(), time.Now().Add(-time.Hour), 100)
	if err != nil || report.Purged != 1 || f.fetch(t, doc.Object.ID).PurgedAt == nil ||
		f.exists(t, f.secure, doc.Object.ObjectKey) {
		t.Fatalf("purge retry = %+v, %v", report, err)
	}
}

func TestHoldArrivingAfterPurgeIntentCannotClaimBytes(t *testing.T) {
	f := newBase(t)
	f.fake = newFakeScanner()
	f.scanner = f.fake
	store := &blockingSecureRemoveStore{Store: f.store, started: make(chan struct{}), release: make(chan struct{})}
	f.store = store
	f.build(t)
	doc := f.upload(t, f.rc(), []byte("concurrent hold and purge"), application.NewUploadInput{})
	if _, err := f.svc.ScanObject(t.Context(), f.tenant, doc.Object.ID); err != nil {
		t.Fatal(err)
	}
	type outcome struct {
		report application.PurgeReport
		err    error
	}
	done := make(chan outcome, 1)
	go func() {
		r, err := f.svc.PurgeExpired(context.Background(), time.Now().Add(time.Minute), 100)
		done <- outcome{r, err}
	}()
	select {
	case <-store.started:
	case <-time.After(10 * time.Second):
		close(store.release)
		t.Fatal("purge did not reach physical removal")
	}
	if _, err := f.svc.PutLegalHold(t.Context(), f.rc(), application.NewLegalHoldInput{
		ObjectID: &doc.Object.ID, Reason: "late hold",
	}); !errors.Is(err, application.ErrObjectNotFound) {
		close(store.release)
		t.Fatalf("hold after committed purge intent = %v", err)
	}
	close(store.release)
	result := <-done
	if result.err != nil || result.report.Purged != 1 || f.exists(t, f.secure, doc.Object.ObjectKey) {
		t.Fatalf("purge after late hold = %+v, %v", result.report, result.err)
	}
}

func TestPurgeFinalCommitFailureRetriesDurableIntent(t *testing.T) {
	f := newFixture(t)
	doc := f.upload(t, f.rc(), []byte("final transaction retry"), application.NewUploadInput{})
	if _, err := f.svc.ScanObject(t.Context(), f.tenant, doc.Object.ID); err != nil {
		t.Fatal(err)
	}
	f.h.AdminExec(`CREATE FUNCTION document.fail_purge_final_test() RETURNS trigger
		LANGUAGE plpgsql AS $$ BEGIN
		IF NEW.purged_at IS NOT NULL AND OLD.purged_at IS NULL THEN
			RAISE EXCEPTION 'injected final purge failure';
		END IF;
		RETURN NEW;
		END $$`)
	f.h.AdminExec(`CREATE TRIGGER tg_fail_purge_final_test BEFORE UPDATE ON document.object
		FOR EACH ROW EXECUTE FUNCTION document.fail_purge_final_test()`)
	if _, err := f.svc.PurgeExpired(t.Context(), time.Now().Add(time.Minute), 100); err == nil {
		t.Fatal("purge unexpectedly committed final metadata")
	}
	if f.exists(t, f.secure, doc.Object.ObjectKey) {
		t.Fatal("physical removal did not precede injected final commit failure")
	}
	var pending, purged bool
	if err := f.h.Admin.QueryRow(t.Context(), `SELECT purge_pending_at IS NOT NULL,purged_at IS NOT NULL
		FROM document.object WHERE tenant_id=$1 AND id=$2`, f.tenant, doc.Object.ID).Scan(&pending, &purged); err != nil || !pending || purged {
		t.Fatalf("post-failure metadata pending=%t purged=%t err=%v", pending, purged, err)
	}
	if _, err := f.svc.PutLegalHold(t.Context(), f.rc(), application.NewLegalHoldInput{
		ObjectID: &doc.Object.ID, Reason: "after physical remove",
	}); !errors.Is(err, application.ErrObjectNotFound) {
		t.Fatalf("hold during final-commit retry window = %v", err)
	}
	f.h.AdminExec(`DROP TRIGGER tg_fail_purge_final_test ON document.object`)
	f.h.AdminExec(`DROP FUNCTION document.fail_purge_final_test()`)
	report, err := f.svc.PurgeExpired(t.Context(), time.Now().Add(-time.Hour), 100)
	if err != nil || report.Purged != 1 || f.fetch(t, doc.Object.ID).PurgedAt == nil {
		t.Fatalf("final commit retry = %+v, %v", report, err)
	}
	report, err = f.svc.PurgeExpired(t.Context(), time.Now().Add(time.Minute), 100)
	if err != nil || report.Purged != 0 {
		t.Fatalf("idempotent final sweep = %+v, %v", report, err)
	}
}

func TestPurgeIntentDownMigrationRefusesUnfinished(t *testing.T) {
	f := newFixture(t)
	doc := f.upload(t, f.rc(), []byte("rollback safety"), application.NewUploadInput{})
	f.h.AdminExec(`UPDATE document.object SET purge_pending_at=clock_timestamp()
		WHERE tenant_id=$1 AND id=$2`, f.tenant, doc.Object.ID)
	script, err := os.ReadFile("../../../db/migrations/000088_document_deletion_intent.down.sql")
	if err != nil {
		t.Fatal(err)
	}
	tx, err := f.h.Admin.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	_, err = tx.Exec(t.Context(), string(script), pgx.QueryExecModeSimpleProtocol)
	_ = tx.Rollback(t.Context())
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23514" ||
		pgErr.ConstraintName != "document_unfinished_purge_intent" {
		t.Fatalf("unfinished down migration = %v, want named check violation", err)
	}
	var pending bool
	if err := f.h.Admin.QueryRow(t.Context(), `SELECT purge_pending_at IS NOT NULL
		FROM document.object WHERE tenant_id=$1 AND id=$2`, f.tenant, doc.Object.ID).Scan(&pending); err != nil || !pending {
		t.Fatalf("rollback erased durable intent: pending=%t err=%v", pending, err)
	}
}
