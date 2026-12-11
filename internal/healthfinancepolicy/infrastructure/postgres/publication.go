package postgres

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/celikbros/kapsora/internal/audit"
	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
	"github.com/celikbros/kapsora/internal/healthfinancepolicy/domain"
	"github.com/celikbros/kapsora/internal/identity"
	identityapp "github.com/celikbros/kapsora/internal/identity/application"
	"github.com/celikbros/kapsora/internal/platform/db"
	"github.com/celikbros/kapsora/internal/platform/sqlcgen"
)

type PublicationRepository struct {
	Pool      *pgxpool.Pool
	Authority identityapp.HealthFinancePolicyAuthority
	Audit     audit.Recorder
}

func NewPublicationRepository(pool *pgxpool.Pool, authority identityapp.HealthFinancePolicyAuthority, recorder ...audit.Recorder) *PublicationRepository {
	r := &PublicationRepository{Pool: pool, Authority: authority, Audit: auditpg.New()}
	if len(recorder) > 0 && !nilPort(recorder[0]) {
		r.Audit = recorder[0]
	}
	return r
}

func nilPort(v any) bool {
	if v == nil {
		return true
	}
	x := reflect.ValueOf(v)
	switch x.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return x.IsNil()
	}
	return false
}

var _ application.Repository = (*PublicationRepository)(nil)

func nullID(id uuid.UUID) uuid.NullUUID { return uuid.NullUUID{UUID: id, Valid: id != uuid.Nil} }
func (r *PublicationRepository) transact(ctx context.Context, rc identity.RequestContext, permission string, fn func(context.Context, pgx.Tx) error) error {
	if r == nil || r.Pool == nil || nilPort(r.Authority) || nilPort(r.Audit) || rc.TenantID == uuid.Nil || rc.Principal.ActorID == uuid.Nil || rc.MembershipID == uuid.Nil {
		return application.ErrInvalid
	}
	return db.WithTenantTx(ctx, r.Pool, db.TenantContext{TenantID: rc.TenantID, ActorID: rc.Principal.ActorID}, func(ctx context.Context, tx pgx.Tx) error {
		status, e := sqlcgen.New(tx).HealthFinancePolicyLockParent(ctx, rc.TenantID)
		if e != nil || status != "ACTIVE" {
			return identity.ErrPermissionDenied
		}
		if e := r.Authority.CheckTx(ctx, tx, rc, permission); e != nil {
			return e
		}
		return fn(ctx, tx)
	})
}
func (r *PublicationRepository) recheck(ctx context.Context, tx pgx.Tx, rc identity.RequestContext, permission string) error {
	return r.Authority.CheckTx(ctx, tx, rc, permission)
}
func hashCommand(operation, key string, cmd any) ([32]byte, [32]byte, error) {
	body, e := json.Marshal(cmd)
	if e != nil {
		return [32]byte{}, [32]byte{}, e
	}
	return sha256.Sum256([]byte(key)), sha256.Sum256(append([]byte("kapsora-health-finance-policy-v1\x00"+operation+"\x00"), body...)), nil
}
func receipt(ctx context.Context, tx pgx.Tx, rc identity.RequestContext, operation string, keyHash, requestHash [32]byte) (*application.CommandResult, error) {
	row, e := sqlcgen.New(tx).HealthFinancePolicyGetReceipt(ctx, sqlcgen.HealthFinancePolicyGetReceiptParams{TenantID: rc.TenantID, ActorID: rc.Principal.ActorID, OperationCode: operation, KeyHash: keyHash[:]})
	if errors.Is(e, pgx.ErrNoRows) {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	if !bytes.Equal(row.RequestHash, requestHash[:]) {
		return nil, application.ErrKeyReused
	}
	var out application.CommandResult
	if e = json.Unmarshal(row.ResultBody, &out); e != nil {
		return nil, e
	}
	out.Replayed = true
	return &out, nil
}
func putReceipt(ctx context.Context, tx pgx.Tx, rc identity.RequestContext, operation string, keyHash, requestHash [32]byte, out application.CommandResult) error {
	body, e := json.Marshal(out)
	if e != nil {
		return e
	}
	return sqlcgen.New(tx).HealthFinancePolicyInsertReceipt(ctx, sqlcgen.HealthFinancePolicyInsertReceiptParams{TenantID: rc.TenantID, ActorID: rc.Principal.ActorID, MembershipID: rc.MembershipID, OperationCode: operation, KeyHash: keyHash[:], RequestHash: requestHash[:], ResultBody: body})
}
func (r *PublicationRepository) audit(ctx context.Context, tx pgx.Tx, rc identity.RequestContext, action, resource, reason string, id uuid.UUID, detail map[string]any) error {
	return r.Audit.Record(ctx, tx, audit.Event{TenantID: nullID(rc.TenantID), ActorID: nullID(rc.Principal.ActorID), MembershipID: nullID(rc.MembershipID), Category: audit.CategoryAdmin, ActionCode: action, ResourceType: resource, ResourceID: nullID(id), Outcome: audit.OutcomeSuccess, ReasonCode: reason, Detail: detail})
}
func head(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) (uuid.UUID, int64, error) {
	row, e := sqlcgen.New(tx).HealthFinancePolicyGetHead(ctx, tenant)
	if errors.Is(e, pgx.ErrNoRows) {
		return uuid.Nil, 0, nil
	}
	return row.ScheduleID, row.RowVersion, e
}
func payerCurrent(ctx context.Context, tx pgx.Tx, tenant, payer uuid.UUID) error {
	if payer == uuid.Nil {
		return nil
	}
	q := sqlcgen.New(tx)
	_, e := q.HealthFinancePolicyLockPayer(ctx, sqlcgen.HealthFinancePolicyLockPayerParams{TenantID: tenant, PayerID: payer})
	if errors.Is(e, pgx.ErrNoRows) {
		return application.ErrInvalid
	}
	if e != nil {
		return e
	}
	ok, e := q.HealthFinancePolicyCheckPayer(ctx, sqlcgen.HealthFinancePolicyCheckPayerParams{TenantID: tenant, PayerID: payer})
	if e != nil && !errors.Is(e, pgx.ErrNoRows) {
		return e
	}
	if errors.Is(e, pgx.ErrNoRows) || ok == nil || !*ok {
		return application.ErrInvalid
	}
	return e
}
func (r *PublicationRepository) CreateContent(ctx context.Context, rc identity.RequestContext, c application.CreateContentCommand) (application.CommandResult, error) {
	var out application.CommandResult
	v, e := application.ValidateContent(c.Content)
	if e != nil || !common(c.Key, c.ReasonCode) {
		return out, application.ErrInvalid
	}
	if !application.ValidSourceEvidenceVersion(c.SupportedSourceEvidenceVersion) || !application.ValidAdmissionContextVersion(c.SupportedAdmissionContextVersion) || application.IsPayerAdmissionContent(c.Content) && !application.AdmissionContextAcknowledged(c.SupportedAdmissionContextVersion) || len(c.Content.SourceEvidence) > 0 && !application.SourceEvidenceAcknowledged(c.SupportedSourceEvidenceVersion) {
		return out, application.ErrInvalid
	}
	canonical := c.Content
	canonical.Value = v.String()
	canonical.SourceEvidence, e = application.CanonicalSourceEvidence(canonical.SourceEvidence, nil)
	if e != nil {
		return out, e
	}
	// Preserve the historical JSON intent exactly for unacknowledged commands.
	// Only a supplied version or nonempty evidence changes a receipt request hash.
	type contentIntent struct {
		Content                          application.ContentInput
		ReasonCode                       string
		SupportedSourceEvidenceVersion   *int `json:"SupportedSourceEvidenceVersion,omitempty"`
		SupportedAdmissionContextVersion *int `json:"SupportedAdmissionContextVersion,omitempty"`
	}
	kh, rh, e := hashCommand("content.create", c.Key, contentIntent{canonical, c.ReasonCode, c.SupportedSourceEvidenceVersion, c.SupportedAdmissionContextVersion})
	if e != nil {
		return out, e
	}
	e = r.transact(ctx, rc, identityapp.PermissionHealthFinancePolicyDraft, func(ctx context.Context, tx pgx.Tx) error {
		prior, e := receipt(ctx, tx, rc, "content.create", kh, rh)
		if e != nil {
			return e
		}
		if prior != nil {
			out = *prior
			return nil
		}
		if e = payerCurrent(ctx, tx, rc.TenantID, canonical.PayerID); e != nil {
			return e
		}
		id, e := uuid.NewV7()
		if e != nil {
			return e
		}
		evidence, e := json.Marshal(canonical.SourceEvidence)
		if e != nil {
			return e
		}
		if len(canonical.SourceEvidence) == 0 {
			evidence = []byte("[]")
		}
		arg := sqlcgen.HealthFinancePolicyInsertContentParams{ID: id, TenantID: rc.TenantID, FieldKey: string(canonical.Key), ScopeType: string(canonical.Scope), PayerID: nullID(canonical.PayerID), CreatedBy: rc.Principal.ActorID, MembershipID: rc.MembershipID, SourceEvidence: evidence}
		switch v.Kind {
		case domain.Integer:
			n, ok := policyBoundedInt32(v.Integer, 0, 5000)
			if !ok {
				return application.ErrInvalid
			}
			arg.ValueInteger = &n
		case domain.Boolean:
			b := v.Boolean
			arg.ValueBoolean = &b
		case domain.Money:
			if e = arg.ValueMoney.Scan(v.String()); e != nil {
				return e
			}
			currency := v.Currency
			arg.CurrencyCode = &currency
		}
		e = sqlcgen.New(tx).HealthFinancePolicyInsertContent(ctx, arg)
		if e != nil {
			return e
		}
		out.ContentVersionID = id
		if e = r.audit(ctx, tx, rc, "health_finance_policy.content.create", "health_finance_policy.content", c.ReasonCode, id, map[string]any{"content_version_id": id.String()}); e != nil {
			return e
		}
		if e = r.recheck(ctx, tx, rc, identityapp.PermissionHealthFinancePolicyDraft); e != nil {
			return e
		}
		return putReceipt(ctx, tx, rc, "content.create", kh, rh, out)
	})
	if e != nil {
		return application.CommandResult{}, e
	}
	return out, nil
}
func common(key, reason string) bool {
	return len(key) >= 16 && len(key) <= 128 && strings.TrimSpace(key) == key && (reason == "OPERATING_REQUIREMENT" || reason == "CORRECT_CONFIGURATION")
}
func date(raw string) bool {
	if len(raw) != 10 {
		return false
	}
	d, e := time.Parse("2006-01-02", raw)
	return e == nil && d.Year() >= 1 && d.Format("2006-01-02") == raw
}
func containsPayerAdmission(s domain.Schedule) bool {
	for _, record := range s.Records {
		if application.IsPayerAdmissionRecord(record) {
			return true
		}
	}
	return false
}

type contentRow struct {
	record         domain.Record
	author         uuid.UUID
	sourceEvidence []application.SourceEvidence
}

func loadContent(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (contentRow, error) {
	row, e := sqlcgen.New(tx).HealthFinancePolicyGetContent(ctx, sqlcgen.HealthFinancePolicyGetContentParams{TenantID: tenant, ID: id})
	if errors.Is(e, pgx.ErrNoRows) {
		return contentRow{}, application.ErrNotFound
	}
	if e != nil {
		return contentRow{}, e
	}
	rec := domain.Record{TenantID: tenant, ContentVersionID: id, Key: domain.Key(row.FieldKey), Scope: domain.Scope(row.ScopeType), PayerID: row.PayerID.UUID}
	if row.ValueInteger != nil {
		rec.Value = strconv.FormatInt(int64(*row.ValueInteger), 10)
	}
	if row.ValueBoolean != nil {
		rec.Value = strconv.FormatBool(*row.ValueBoolean)
	}
	if row.ValueMoney != "" {
		rec.Value = row.ValueMoney
	}
	if row.CurrencyCode != nil {
		rec.Currency = *row.CurrencyCode
	}
	field, ok := domain.Lookup(rec.Key)
	if !ok {
		return contentRow{}, domain.ErrConfiguration
	}
	value, e := domain.ParseValue(field, rec.Value, rec.Currency)
	if e != nil {
		return contentRow{}, domain.ErrConfiguration
	}
	rec.Value = value.String()
	var evidence []application.SourceEvidence
	if e = json.Unmarshal(row.SourceEvidence, &evidence); e != nil {
		return contentRow{}, domain.ErrConfiguration
	}
	evidence, e = application.CanonicalSourceEvidence(evidence, nil)
	if e != nil {
		return contentRow{}, domain.ErrConfiguration
	}
	if evidence == nil {
		evidence = []application.SourceEvidence{}
	}
	return contentRow{rec, row.CreatedBy, evidence}, nil
}
func loadSchedule(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (application.ScheduleView, []uuid.UUID, error) {
	q := sqlcgen.New(tx)
	row, e := q.HealthFinancePolicyGetSchedule(ctx, sqlcgen.HealthFinancePolicyGetScheduleParams{TenantID: tenant, ID: id})
	if errors.Is(e, pgx.ErrNoRows) {
		return application.ScheduleView{}, nil, application.ErrNotFound
	}
	if e != nil {
		return application.ScheduleView{}, nil, e
	}
	out := application.ScheduleView{Schedule: domain.Schedule{TenantID: tenant, RevisionID: id}, ExpectedHeadID: row.ExpectedHeadID.UUID, AuthorID: row.CreatedBy, Published: row.Published}
	entries, e := q.HealthFinancePolicyGetEntries(ctx, sqlcgen.HealthFinancePolicyGetEntriesParams{TenantID: tenant, ScheduleID: id})
	if e != nil {
		return out, nil, e
	}
	if len(entries) != int(row.EntryCount) {
		return out, nil, domain.ErrConfiguration
	}
	authors := make([]uuid.UUID, 0, len(entries))
	out.ContentEvidence = make([][]application.SourceEvidence, 0, len(entries))
	for i, x := range entries {
		if int(x.Ordinal) != i {
			return out, nil, domain.ErrConfiguration
		}
		c, e := loadContent(ctx, tx, tenant, x.ContentID)
		if e != nil {
			return out, nil, e
		}
		rec := c.record
		rec.From = x.EffectiveFrom.Time.Format("2006-01-02")
		if x.EffectiveTo.Valid {
			rec.To = x.EffectiveTo.Time.Format("2006-01-02")
		}
		out.Schedule.Records = append(out.Schedule.Records, rec)
		authors = append(authors, c.author)
		out.ContentEvidence = append(out.ContentEvidence, c.sourceEvidence)
	}
	out.ContentAuthors = authors
	return out, authors, nil
}

func (r *PublicationRepository) SubmitSchedule(ctx context.Context, rc identity.RequestContext, c application.SubmitScheduleCommand) (application.CommandResult, error) {
	var out application.CommandResult
	if !common(c.Key, c.ReasonCode) || !application.ValidAdmissionContextVersion(c.SupportedAdmissionContextVersion) || len(c.Entries) > 1000 {
		return out, application.ErrInvalid
	}
	for _, x := range c.Entries {
		if x.ContentVersionID == uuid.Nil || !date(x.From) || (x.To != "" && (!date(x.To) || x.To <= x.From)) {
			return out, application.ErrInvalid
		}
	}
	type intent struct {
		ExpectedHeadID                   uuid.UUID
		Entries                          []application.IntervalInput
		ReasonCode                       string
		SupportedAdmissionContextVersion *int `json:"SupportedAdmissionContextVersion,omitempty"`
	}
	kh, rh, e := hashCommand("schedule.submit", c.Key, intent{c.ExpectedHeadID, c.Entries, c.ReasonCode, c.SupportedAdmissionContextVersion})
	if e != nil {
		return out, e
	}
	e = r.transact(ctx, rc, identityapp.PermissionHealthFinancePolicyDraft, func(ctx context.Context, tx pgx.Tx) error {
		prior, e := receipt(ctx, tx, rc, "schedule.submit", kh, rh)
		if e != nil {
			return e
		}
		if prior != nil {
			out = *prior
			return nil
		}
		current, _, e := head(ctx, tx, rc.TenantID)
		if e != nil {
			return e
		}
		if current != c.ExpectedHeadID {
			return application.ErrStale
		}
		if current != uuid.Nil && !application.AdmissionContextAcknowledged(c.SupportedAdmissionContextVersion) {
			priorView, _, err := loadSchedule(ctx, tx, rc.TenantID, current)
			if err != nil {
				return err
			}
			if containsPayerAdmission(priorView.Schedule) {
				return application.ErrInvalid
			}
		}
		id, e := uuid.NewV7()
		if e != nil {
			return e
		}
		schedule := domain.Schedule{TenantID: rc.TenantID, RevisionID: id}
		for _, x := range c.Entries {
			cr, e := loadContent(ctx, tx, rc.TenantID, x.ContentVersionID)
			if e != nil {
				return e
			}
			rec := cr.record
			rec.From = x.From
			rec.To = x.To
			schedule.Records = append(schedule.Records, rec)
			if e = payerCurrent(ctx, tx, rc.TenantID, rec.PayerID); e != nil {
				return e
			}
		}
		if e = schedule.Validate(); e != nil {
			return application.ErrInvalid
		}
		if containsPayerAdmission(schedule) && !application.AdmissionContextAcknowledged(c.SupportedAdmissionContextVersion) {
			return application.ErrInvalid
		}
		entryCount, ok := policyBoundedInt32(len(c.Entries), 0, 1000)
		if !ok {
			return application.ErrInvalid
		}
		e = sqlcgen.New(tx).HealthFinancePolicyInsertSchedule(ctx, sqlcgen.HealthFinancePolicyInsertScheduleParams{ID: id, TenantID: rc.TenantID, ExpectedHeadID: nullID(c.ExpectedHeadID), EntryCount: entryCount, CreatedBy: rc.Principal.ActorID, MembershipID: rc.MembershipID, ReasonCode: c.ReasonCode})
		if e != nil {
			return e
		}
		for i, x := range c.Entries {
			ordinal, ok := policyBoundedInt32(i, 0, 999)
			if !ok {
				return application.ErrInvalid
			}
			from, _ := time.Parse("2006-01-02", x.From)
			to := pgtype.Date{}
			if x.To != "" {
				d, _ := time.Parse("2006-01-02", x.To)
				to = pgtype.Date{Time: d, Valid: true}
			}
			e = sqlcgen.New(tx).HealthFinancePolicyInsertEntry(ctx, sqlcgen.HealthFinancePolicyInsertEntryParams{TenantID: rc.TenantID, ScheduleID: id, Ordinal: ordinal, ContentID: x.ContentVersionID, EffectiveFrom: pgtype.Date{Time: from, Valid: true}, EffectiveTo: to})
			if e != nil {
				return e
			}
		}
		out.ScheduleRevisionID = id
		out.HeadRevisionID = current
		if e = r.audit(ctx, tx, rc, "health_finance_policy.schedule.submit", "health_finance_policy.schedule", c.ReasonCode, id, map[string]any{"schedule_revision_id": id.String(), "previous_head_id": current.String(), "entry_count": len(c.Entries)}); e != nil {
			return e
		}
		if e = r.recheck(ctx, tx, rc, identityapp.PermissionHealthFinancePolicyDraft); e != nil {
			return e
		}
		return putReceipt(ctx, tx, rc, "schedule.submit", kh, rh, out)
	})
	if e != nil {
		return application.CommandResult{}, e
	}
	return out, nil
}

func (r *PublicationRepository) PublishSchedule(ctx context.Context, rc identity.RequestContext, c application.PublishScheduleCommand) (application.CommandResult, error) {
	var out application.CommandResult
	if !common(c.Key, c.ReasonCode) || c.ScheduleID == uuid.Nil || !application.ValidSourceEvidenceVersion(c.SupportedSourceEvidenceVersion) || !application.ValidAdmissionContextVersion(c.SupportedAdmissionContextVersion) {
		return out, application.ErrInvalid
	}
	type intent struct {
		ScheduleID, ExpectedHeadID       uuid.UUID
		ReasonCode                       string
		SupportedSourceEvidenceVersion   *int `json:"SupportedSourceEvidenceVersion,omitempty"`
		SupportedAdmissionContextVersion *int `json:"SupportedAdmissionContextVersion,omitempty"`
	}
	kh, rh, e := hashCommand("schedule.publish", c.Key, intent{c.ScheduleID, c.ExpectedHeadID, c.ReasonCode, c.SupportedSourceEvidenceVersion, c.SupportedAdmissionContextVersion})
	if e != nil {
		return out, e
	}
	e = r.transact(ctx, rc, identityapp.PermissionHealthFinancePolicyPublish, func(ctx context.Context, tx pgx.Tx) error {
		prior, e := receipt(ctx, tx, rc, "schedule.publish", kh, rh)
		if e != nil {
			return e
		}
		if prior != nil {
			out = *prior
			return nil
		}
		current, version, e := head(ctx, tx, rc.TenantID)
		if e != nil {
			return e
		}
		view, authors, e := loadSchedule(ctx, tx, rc.TenantID, c.ScheduleID)
		if e != nil {
			return e
		}
		if current != c.ExpectedHeadID || current != view.ExpectedHeadID || view.Published {
			return application.ErrStale
		}
		payerAdmission := containsPayerAdmission(view.Schedule)
		if current != uuid.Nil {
			priorView, _, err := loadSchedule(ctx, tx, rc.TenantID, current)
			if err != nil {
				return err
			}
			payerAdmission = payerAdmission || containsPayerAdmission(priorView.Schedule)
		}
		if payerAdmission && !application.AdmissionContextAcknowledged(c.SupportedAdmissionContextVersion) {
			return application.ErrInvalid
		}
		if containsPayerAdmission(view.Schedule) {
			if _, err := sqlcgen.New(tx).HealthFinancePolicyGetAdmissionPayerActivation(ctx, rc.TenantID); errors.Is(err, pgx.ErrNoRows) {
				return application.ErrAdmissionPayerActivationBlocked
			} else if err != nil {
				return err
			}
		}
		hasEvidence, e := sqlcgen.New(tx).HealthFinancePolicyScheduleHasSourceEvidence(ctx, sqlcgen.HealthFinancePolicyScheduleHasSourceEvidenceParams{TenantID: rc.TenantID, ScheduleID: c.ScheduleID})
		if e != nil {
			return e
		}
		if current != uuid.Nil {
			baseHasEvidence, err := sqlcgen.New(tx).HealthFinancePolicyScheduleHasSourceEvidence(ctx, sqlcgen.HealthFinancePolicyScheduleHasSourceEvidenceParams{TenantID: rc.TenantID, ScheduleID: current})
			if err != nil {
				return err
			}
			hasEvidence = hasEvidence || baseHasEvidence
		}
		if hasEvidence && !application.SourceEvidenceAcknowledged(c.SupportedSourceEvidenceVersion) {
			return application.ErrInvalid
		}
		if view.AuthorID == rc.Principal.ActorID {
			return application.ErrMakerCheckerSame
		}
		for _, author := range authors {
			if author == rc.Principal.ActorID {
				return application.ErrMakerCheckerSame
			}
		}
		if e = view.Schedule.Validate(); e != nil {
			return application.ErrInvalid
		}
		for _, rec := range view.Schedule.Records {
			if e = payerCurrent(ctx, tx, rc.TenantID, rec.PayerID); e != nil {
				return e
			}
		}
		publicationID, e := uuid.NewV7()
		if e != nil {
			return e
		}
		e = sqlcgen.New(tx).HealthFinancePolicyInsertPublication(ctx, sqlcgen.HealthFinancePolicyInsertPublicationParams{ID: publicationID, TenantID: rc.TenantID, ScheduleID: c.ScheduleID, PreviousScheduleID: nullID(current), PublishedBy: rc.Principal.ActorID, MembershipID: rc.MembershipID, ReasonCode: c.ReasonCode})
		if e != nil {
			return e
		}
		if version == 0 {
			e = sqlcgen.New(tx).HealthFinancePolicyInsertFirstHead(ctx, sqlcgen.HealthFinancePolicyInsertFirstHeadParams{TenantID: rc.TenantID, ScheduleID: c.ScheduleID})
		} else {
			var affected int64
			affected, e = sqlcgen.New(tx).HealthFinancePolicyCASHead(ctx, sqlcgen.HealthFinancePolicyCASHeadParams{ScheduleID: c.ScheduleID, TenantID: rc.TenantID, RowVersion: version})
			if e == nil && affected != 1 {
				return application.ErrStale
			}
		}
		if e != nil {
			return e
		}
		out.ScheduleRevisionID = c.ScheduleID
		out.HeadRevisionID = c.ScheduleID
		if e = r.audit(ctx, tx, rc, "health_finance_policy.schedule.publish", "health_finance_policy.schedule", c.ReasonCode, c.ScheduleID, map[string]any{"schedule_revision_id": c.ScheduleID.String(), "previous_head_id": current.String(), "new_head_id": c.ScheduleID.String(), "entry_count": len(view.Schedule.Records)}); e != nil {
			return e
		}
		if e = r.recheck(ctx, tx, rc, identityapp.PermissionHealthFinancePolicyPublish); e != nil {
			return e
		}
		return putReceipt(ctx, tx, rc, "schedule.publish", kh, rh, out)
	})
	if e != nil {
		return application.CommandResult{}, e
	}
	return out, nil
}
func (r *PublicationRepository) ReadHead(ctx context.Context, rc identity.RequestContext) (application.ScheduleView, error) {
	var out application.ScheduleView
	e := r.transact(ctx, rc, identityapp.PermissionHealthFinancePolicyRead, func(ctx context.Context, tx pgx.Tx) error {
		current, _, e := head(ctx, tx, rc.TenantID)
		if e != nil {
			return e
		}
		if current == uuid.Nil {
			return application.ErrNotFound
		}
		out, _, e = loadSchedule(ctx, tx, rc.TenantID, current)
		if e == nil {
			out.HeadRevisionID = current
		}
		return e
	})
	return out, e
}
func (r *PublicationRepository) ReadSchedule(ctx context.Context, rc identity.RequestContext, id uuid.UUID) (application.ScheduleView, error) {
	var out application.ScheduleView
	if id == uuid.Nil {
		return out, application.ErrInvalid
	}
	e := r.transact(ctx, rc, identityapp.PermissionHealthFinancePolicyRead, func(ctx context.Context, tx pgx.Tx) error {
		var e error
		out, _, e = loadSchedule(ctx, tx, rc.TenantID, id)
		if e != nil {
			return e
		}
		out.HeadRevisionID, _, e = head(ctx, tx, rc.TenantID)
		return e
	})
	return out, e
}
