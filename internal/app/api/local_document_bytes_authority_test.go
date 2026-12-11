package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	documentapp "github.com/celikbros/kapsora/internal/document/application"
	documentpg "github.com/celikbros/kapsora/internal/document/infrastructure/postgres"
	healthapp "github.com/celikbros/kapsora/internal/health/application"
	healthpg "github.com/celikbros/kapsora/internal/health/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/platform/httpx"
	"github.com/celikbros/kapsora/internal/platform/objectstore"
	"github.com/celikbros/kapsora/internal/platform/ratelimit"
)

// The real Local store owns temporary files; only Open is counted to prove refusal
// before byte access. These tests set synthetic CLEAN rows directly: scanner behavior
// is covered by the separate document application pipeline test.
type localBytesReviewStore struct {
	*objectstore.Local
	opens     int
	protected []byte
}

func (s *localBytesReviewStore) Open(ctx context.Context, bucket, key string) (io.ReadCloser, error) {
	s.opens++
	return s.Local.Open(ctx, bucket, key)
}

func localBytesReviewWire(t *testing.T, p *hf013nPilot, withReport bool) *localBytesReviewStore {
	t.Helper()
	local, err := objectstore.NewLocal(objectstore.LocalOptions{Home: t.TempDir(), MaxUploadBytes: 25 << 20})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = local.Close() })
	store := &localBytesReviewStore{Local: local}
	cursors, err := httpx.NewCursorCodec([]byte("local-bytes-authority-review-key-32"))
	if err != nil {
		t.Fatal(err)
	}
	var health *healthapp.Service
	if withReport {
		health, err = healthapp.New(healthapp.Deps{Pool: p.h.App, Repo: healthpg.New(),
			Reports: healthpg.NewReports(), Audit: auditpg.New(), Cursors: cursors, Logger: p.logger})
		if err != nil {
			t.Fatal(err)
		}
	}
	documents, err := documentapp.New(documentapp.Deps{Pool: p.h.App, Repo: documentpg.New(),
		Store: store, Audit: auditpg.New(), Cursors: cursors, Logger: p.logger,
		Storage: documentapp.Storage{Local: true, MaxUploadBytes: 25 << 20}, ReportAuthority: health})
	if err != nil {
		t.Fatal(err)
	}
	p.router = newRouter(routerDeps{cfg: p.cfg, pool: p.h.App, logger: p.logger,
		ident: p.ident, health: health, documents: documents, limiter: ratelimit.NewPostgres(p.h.App)})
	return store
}

func localBytesReviewClean(t *testing.T, p *hf013nPilot, store *localBytesReviewStore, id string, content []byte) string {
	t.Helper()
	var key string
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT object_key FROM document.object WHERE tenant_id=$1 AND id=$2`,
		p.tenant, uuid.MustParse(id)).Scan(&key); err != nil {
		t.Fatal(err)
	}
	if err := store.Write(context.Background(), "secure", key, content, "application/pdf"); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(content)
	p.h.AdminExec(`UPDATE document.object SET bucket='secure',scan_status='CLEAN',byte_size=$3,sha256=$4
		WHERE tenant_id=$1 AND id=$2`, p.tenant, uuid.MustParse(id), len(content), digest[:])
	return key
}

func localBytesReviewDownload(t *testing.T, p *hf013nPilot, actor, id, app string) string {
	t.Helper()
	status, body, _ := p.request(actor, http.MethodPost, "/api/v1/documents/"+id+"/download", nil,
		map[string]string{"X-Kapsora-App": app})
	if status != http.StatusOK {
		t.Fatalf("%s download status=%d body=%v", actor, status, body)
	}
	route, ok := body["url"].(string)
	if !ok || route != "/api/v1/documents/"+id+"/bytes" {
		t.Fatalf("download must expose only logical byte route: %v", body)
	}
	return route
}

func localBytesReviewDenied(t *testing.T, p *hf013nPilot, store *localBytesReviewStore,
	actor, route string, headers map[string]string, allowed ...int) *httptest.ResponseRecorder {
	t.Helper()
	before := store.opens
	w := documentAuthorityReviewRaw(p, actor, http.MethodGet, route, nil, headers)
	matched := false
	for _, status := range allowed {
		if w.Code == status {
			matched = true
		}
	}
	if !matched || store.opens != before ||
		(len(store.protected) > 0 && bytes.Contains(w.Body.Bytes(), store.protected)) {
		t.Fatalf("denied GET status=%d allowed=%v opens=%d body=%q", w.Code, allowed, store.opens-before, w.Body.String())
	}
	return w
}

func TestLocalDocumentBytesAuthenticatedMemberBoundary(t *testing.T) {
	p := newHF013nPilot(t)
	store := localBytesReviewWire(t, p, false)
	_, grant := memberDocumentReviewPerson(t, p, "reader")
	memberDocumentReviewPerson(t, p, "ungranted")
	content := []byte("synthetic private PDF bytes")
	store.protected = content
	// The reservation is an actual authenticated member command. Only the test
	// fixture promotes its row to CLEAN; this is not a scanner acceptance test.
	id := memberDocumentReviewReserve(t, p, "reader", "local-bytes-member-"+uuid.NewString())
	key := localBytesReviewClean(t, p, store, id, content)
	route := localBytesReviewDownload(t, p, "reader", id, "member")
	if strings.Contains(route, key) || strings.Contains(route, "secure") {
		t.Fatalf("byte route leaked storage location: %s", route)
	}
	w := documentAuthorityReviewRaw(p, "reader", http.MethodGet, route, nil,
		map[string]string{"X-Kapsora-App": "member"})
	if w.Code != http.StatusOK || !bytes.Equal(w.Body.Bytes(), content) || int64(w.Body.Len()) != int64(len(content)) {
		t.Fatalf("authorized byte GET status=%d body=%q", w.Code, w.Body.String())
	}
	wantHash := sha256.Sum256(content)
	gotHash := sha256.Sum256(w.Body.Bytes())
	if gotHash != wantHash || w.Header().Get("Cache-Control") != "no-store" ||
		w.Header().Get("X-Content-Type-Options") != "nosniff" ||
		w.Header().Get("Content-Type") != "application/pdf" ||
		w.Header().Get("Content-Disposition") != "attachment" {
		t.Fatalf("authorized byte digest or security headers changed: hash=%s headers=%v",
			hex.EncodeToString(gotHash[:]), w.Header())
	}

	localBytesReviewDenied(t, p, store, "ungranted", route,
		map[string]string{"X-Kapsora-App": "member"}, http.StatusNotFound, http.StatusForbidden)
	localBytesReviewDenied(t, p, store, "otherReader", route,
		map[string]string{"X-Kapsora-App": "member", "X-Tenant-ID": p.other.String()},
		http.StatusNotFound, http.StatusForbidden)
	localBytesReviewDenied(t, p, store, "", route, nil, http.StatusUnauthorized)
	rangeResponse := localBytesReviewDenied(t, p, store, "reader", route,
		map[string]string{"X-Kapsora-App": "member", "Range": "bytes=0-1"},
		http.StatusRequestedRangeNotSatisfiable)
	if rangeResponse.Header().Get("Content-Range") != "bytes */*" {
		t.Fatalf("invalid Range response header: %v", rangeResponse.Header())
	}
	localBytesReviewDenied(t, p, store, "reader", "/api/v1/documents/not-a-uuid/bytes",
		map[string]string{"X-Kapsora-App": "member"}, http.StatusNotFound)

	// Revoke the persisted PERSON grant after URL issuance. The same route must
	// take its authority from the current DB state, before touching storage.
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, grant)
	localBytesReviewDenied(t, p, store, "reader", route,
		map[string]string{"X-Kapsora-App": "member"}, http.StatusForbidden, http.StatusNotFound)
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(clock_timestamp()-interval '1 hour',NULL,'[)') WHERE id=$1`, grant)
	_ = localBytesReviewDownload(t, p, "reader", id, "member")
	p.h.AdminExec(`UPDATE iam.session SET revoked_at=clock_timestamp() WHERE actor_id=$1 AND active_tenant_id=$2`,
		p.actors["reader"].id, p.tenant)
	localBytesReviewDenied(t, p, store, "reader", route,
		map[string]string{"X-Kapsora-App": "member"}, http.StatusUnauthorized)
}

func TestLocalDocumentBytesUncleanPurgedAndReportAuthority(t *testing.T) {
	p := newHF013nPilot(t)
	seed := hf013nSeedAdmission(t, p, func() time.Time {
		return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	})
	store := localBytesReviewWire(t, p, true)
	p.grant(p.tenant, p.actors["maker"].member, "LOCAL_BYTES_DOCUMENT", []string{
		"document.upload", "document.read", "health.case.read",
	})
	clinicalGrant := p.grant(p.tenant, p.actors["maker"].member, "LOCAL_BYTES_CLINICAL", []string{
		"health.clinical.read",
	})
	id := documentAuthorityReviewCreate(t, p, "maker", seed.provider, "local-bytes-report-"+uuid.NewString())
	route := "/api/v1/documents/" + id + "/bytes"
	content := []byte("synthetic report attachment")
	store.protected = content
	localBytesReviewClean(t, p, store, id, content)
	// Establish authority to this exact file before changing only its scan state.
	_ = localBytesReviewDownload(t, p, "maker", id, "backoffice")
	clean := documentAuthorityReviewRaw(p, "maker", http.MethodGet, route, nil,
		map[string]string{"X-Kapsora-App": "backoffice"})
	if clean.Code != http.StatusOK || !bytes.Equal(clean.Body.Bytes(), content) {
		t.Fatalf("clean control status=%d body=%q", clean.Code, clean.Body.String())
	}
	p.h.AdminExec(`UPDATE document.object SET bucket='quarantine',scan_status='PENDING'
		WHERE tenant_id=$1 AND id=$2`, p.tenant, uuid.MustParse(id))
	pending := localBytesReviewDenied(t, p, store, "maker", route,
		map[string]string{"X-Kapsora-App": "backoffice"}, http.StatusConflict)
	if !bytes.Contains(pending.Body.Bytes(), []byte(`"DOCUMENT_NOT_SCANNED"`)) {
		t.Fatalf("pending file refusal changed: %s", pending.Body.String())
	}
	p.h.AdminExec(`UPDATE document.object SET bucket='secure',scan_status='CLEAN'
		WHERE tenant_id=$1 AND id=$2`, p.tenant, uuid.MustParse(id))
	reportID := uuid.New()
	reportTypeReviewInsert(p, reportID, seed.person, &seed.provider, nil, "ONCOLOGY",
		time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC))
	p.h.AdminExec(`INSERT INTO document.link(tenant_id,object_id,aggregate_type,aggregate_id,document_type_code)
		VALUES($1,$2,'MEDICAL_REPORT',$3,'MEDICAL_REPORT')`, p.tenant, uuid.MustParse(id), reportID)
	route = localBytesReviewDownload(t, p, "maker", id, "backoffice")
	w := documentAuthorityReviewRaw(p, "maker", http.MethodGet, route, nil,
		map[string]string{"X-Kapsora-App": "backoffice"})
	if w.Code != http.StatusOK || !bytes.Equal(w.Body.Bytes(), content) {
		t.Fatalf("authorized report bytes status=%d body=%q", w.Code, w.Body.String())
	}
	// A previously issued route cannot outlive the report's clinical grant.
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)')
		WHERE id=$1`, clinicalGrant)
	localBytesReviewDenied(t, p, store, "maker", route,
		map[string]string{"X-Kapsora-App": "backoffice"}, http.StatusNotFound, http.StatusForbidden)
	p.grant(p.tenant, p.actors["maker"].member, "LOCAL_BYTES_CLINICAL_RESTORE", []string{"health.clinical.read"})
	beforePurge := documentAuthorityReviewRaw(p, "maker", http.MethodGet, route, nil,
		map[string]string{"X-Kapsora-App": "backoffice"})
	if beforePurge.Code != http.StatusOK || !bytes.Equal(beforePurge.Body.Bytes(), content) {
		t.Fatalf("restored clinical grant control status=%d body=%q", beforePurge.Code, beforePurge.Body.String())
	}
	p.h.AdminExec(`UPDATE document.object SET purged_at=clock_timestamp() WHERE tenant_id=$1 AND id=$2`,
		p.tenant, uuid.MustParse(id))
	purged := localBytesReviewDenied(t, p, store, "maker", route,
		map[string]string{"X-Kapsora-App": "backoffice"}, http.StatusConflict)
	if !bytes.Contains(purged.Body.Bytes(), []byte(`"DOCUMENT_PURGED"`)) {
		t.Fatalf("purged file refusal changed: %s", purged.Body.String())
	}
}
