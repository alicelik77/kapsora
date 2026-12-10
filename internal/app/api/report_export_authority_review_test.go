package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	documentapp "github.com/celikbros/kapsora/internal/document/application"
	documentpg "github.com/celikbros/kapsora/internal/document/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/platform/httpx"
	"github.com/celikbros/kapsora/internal/platform/objectstore"
	"github.com/celikbros/kapsora/internal/platform/outbox"
	"github.com/celikbros/kapsora/internal/platform/ratelimit"
	reportapp "github.com/celikbros/kapsora/internal/report/application"
	reportgw "github.com/celikbros/kapsora/internal/report/infrastructure/gateway"
	reportpg "github.com/celikbros/kapsora/internal/report/infrastructure/postgres"
)

func reportAuthorityPilot(t *testing.T) *hf013nPilot {
	t.Helper()
	p := newHF013nPilot(t)
	cursors, err := httpx.NewCursorCodec([]byte("report-authority-review-cursor-key"))
	if err != nil {
		t.Fatal(err)
	}
	reports, err := reportapp.New(reportapp.Deps{Pool: p.h.App, Repo: reportpg.New(),
		Audit: auditpg.New(), Cursors: cursors, Logger: p.logger})
	if err != nil {
		t.Fatal(err)
	}
	p.router = newRouter(routerDeps{cfg: p.cfg, pool: p.h.App, logger: p.logger,
		ident: p.ident, reports: reports, limiter: ratelimit.NewPostgres(p.h.App)})
	return p
}

func reportExportBody(kind string, provider *uuid.UUID) map[string]any {
	body := map[string]any{"kind": kind, "format": "CSV"}
	if provider != nil {
		body["providerOrganizationId"] = provider.String()
	}
	if kind == "PROVIDER_STATEMENT" {
		body["periodFrom"] = "2026-03-01"
		body["periodTo"] = "2026-03-31"
	}
	return body
}

func reportExportCreate(p *hf013nPilot, actor, kind string, provider *uuid.UUID, key string) (int, map[string]any) {
	app := "provider"
	if actor == "maker" {
		app = "backoffice"
	}
	status, body, _ := p.request(actor, http.MethodPost, "/api/v1/exports/",
		reportExportBody(kind, provider), map[string]string{"X-Kapsora-App": app, "Idempotency-Key": "report-review-" + key})
	return status, body
}

// The authenticated provider grant must not queue a tenant-wide worker job.
func TestReportExportAuthorityProviderGrantCannotQueueTenantWide(t *testing.T) {
	p := reportAuthorityPilot(t)
	a := p.h.CreateTenantOrganization(p.tenant, "Export provider A", "PROVIDER")
	b := p.h.CreateTenantOrganization(p.tenant, "Export provider B", "PROVIDER")
	p.scopedConsumerActor("reportexporter", a, b, "report.export")
	status, body, _ := p.request("reportexporter", http.MethodPost, "/api/v1/exports/",
		map[string]any{"kind": "SETTLEMENTS", "format": "CSV"},
		map[string]string{"X-Kapsora-App": "provider", "Idempotency-Key": "report-tenant-wide-denied"})
	if status != http.StatusForbidden {
		t.Fatalf("organization-scoped export queued a tenant-wide worker job: status=%d body=%v", status, body)
	}
	var exports, outbox int
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM report.export WHERE tenant_id=$1`, p.tenant).Scan(&exports); err != nil {
		t.Fatal(err)
	}
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM system.outbox_event WHERE tenant_id=$1 AND event_type='report.export.requested'`, p.tenant).Scan(&outbox); err != nil {
		t.Fatal(err)
	}
	if exports != 0 || outbox != 0 {
		t.Fatalf("denied export caused side effects: exports=%d outbox=%d", exports, outbox)
	}
}

func TestReportExportAuthorityMixedGrantScopeAndSensitiveKind(t *testing.T) {
	p := reportAuthorityPilot(t)
	a := p.h.CreateTenantOrganization(p.tenant, "Export A", "PROVIDER")
	b := p.h.CreateTenantOrganization(p.tenant, "Export B", "PROVIDER")
	_, exportRole := p.scopedConsumerActor("reportmixed", a, b, "report.export")
	var readSensitiveRole uuid.UUID
	if err := p.h.Admin.QueryRow(context.Background(), `INSERT INTO iam.role(tenant_id,code,name)
		VALUES($1,'REPORT_READ_SENSITIVE_B','Report read/sensitive B') RETURNING id`, p.tenant).Scan(&readSensitiveRole); err != nil {
		t.Fatal(err)
	}
	for _, permission := range []string{"report.read", "report.export.sensitive"} {
		p.h.AdminExec(`INSERT INTO iam.role_permission(tenant_id,role_id,permission_code) VALUES($1,$2,$3)`,
			p.tenant, readSensitiveRole, permission)
	}
	p.h.AdminExec(`UPDATE iam.access_grant SET role_id=$1 WHERE tenant_id=$2 AND tenant_membership_id=$3 AND role_id=$4 AND scope_id=$5`,
		readSensitiveRole, p.tenant, p.actors["reportmixed"].member, exportRole, b)
	var before int
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM report.export WHERE tenant_id=$1`, p.tenant).Scan(&before); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"PROVIDER_STATEMENT", "BATCH", "SETTLEMENTS", "CLAIMS", "RECONCILIATION"} {
		statusA, bodyA := reportExportCreate(p, "reportmixed", kind, &a, "mixed-A-"+kind)
		if kind == "CLAIMS" {
			if statusA != http.StatusForbidden || bodyA["code"] != "EXPORT_SENSITIVE_REQUIRED" {
				t.Fatalf("%s A used B sensitive grant: status=%d body=%v", kind, statusA, bodyA)
			}
		} else if statusA != http.StatusAccepted {
			t.Fatalf("%s A export denied: status=%d body=%v", kind, statusA, bodyA)
		}
		statusB, bodyB := reportExportCreate(p, "reportmixed", kind, &b, "mixed-B-"+kind)
		if statusB != http.StatusForbidden {
			t.Fatalf("%s B borrowed A export grant: status=%d body=%v", kind, statusB, bodyB)
		}
		if kind != "PROVIDER_STATEMENT" {
			statusWide, bodyWide := reportExportCreate(p, "reportmixed", kind, nil, "mixed-wide-"+kind)
			if statusWide != http.StatusForbidden {
				t.Fatalf("%s omitted provider used only organization grants: status=%d body=%v", kind, statusWide, bodyWide)
			}
		}
	}
	var after, events int
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM report.export WHERE tenant_id=$1`, p.tenant).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM system.outbox_event WHERE tenant_id=$1 AND event_type='report.export.requested'`, p.tenant).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if after-before != 4 || events != 4 {
		t.Fatalf("denied creations had side effects: exports added=%d outbox events=%d, want 4", after-before, events)
	}
	// Adding sensitive to the same A grant must make CLAIMS available without broadening B.
	p.h.AdminExec(`INSERT INTO iam.role_permission(tenant_id,role_id,permission_code) VALUES($1,$2,'report.export.sensitive')`, p.tenant, exportRole)
	if status, body := reportExportCreate(p, "reportmixed", "CLAIMS", &a, "mixed-A-CLAIMS-authorized"); status != http.StatusAccepted {
		t.Fatalf("CLAIMS A with aligned sensitive grant denied: status=%d body=%v", status, body)
	}
}

func TestReportExportAuthorityMetadataScopeBeforePagination(t *testing.T) {
	p := reportAuthorityPilot(t)
	a := p.h.CreateTenantOrganization(p.tenant, "Metadata A", "PROVIDER")
	b := p.h.CreateTenantOrganization(p.tenant, "Metadata B", "PROVIDER")
	p.grant(p.tenant, p.actors["maker"].member, "REPORT_METADATA_MAKER", []string{"report.export"})
	p.scopedConsumerActor("reportreadA", a, b, "report.read")
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)')
		WHERE tenant_id=$1 AND tenant_membership_id=$2 AND scope_id=$3`, p.tenant, p.actors["reportreadA"].member, b)
	ids := make([]string, 0, 3)
	for i, provider := range []*uuid.UUID{&a, &b, &a} {
		status, body := reportExportCreate(p, "maker", "SETTLEMENTS", provider, "metadata-create-"+uuid.NewString())
		if status != http.StatusAccepted {
			t.Fatalf("seed export %d: status=%d body=%v", i, status, body)
		}
		ids = append(ids, body["id"].(string))
		time.Sleep(2 * time.Millisecond)
	}
	base := "/api/v1/exports/"
	for _, tc := range []struct {
		id   string
		want int
	}{{ids[0], 200}, {ids[1], 404}, {ids[2], 200}} {
		status, body, _ := p.request("reportreadA", http.MethodGet, base+tc.id, nil,
			map[string]string{"X-Kapsora-App": "provider"})
		if status != tc.want {
			t.Fatalf("metadata GET %s: status=%d want=%d body=%v", tc.id, status, tc.want, body)
		}
	}
	p.grant(p.other, p.actors["otherReader"].member, "REPORT_OTHER_TENANT_READER", []string{"report.read"})
	if status, body, _ := p.request("otherReader", http.MethodGet, base+ids[0], nil,
		map[string]string{"X-Tenant-ID": p.other.String(), "X-Kapsora-App": "backoffice"}); status != http.StatusNotFound {
		t.Fatalf("cross-tenant metadata distinguishable: status=%d body=%v", status, body)
	}
	seen := map[string]bool{}
	cursor := ""
	for page := 0; page < 3; page++ {
		path := base + "?mine=false&limit=1"
		if cursor != "" {
			path += "&cursor=" + url.QueryEscape(cursor)
		}
		status, body, _ := p.request("reportreadA", http.MethodGet, path, nil,
			map[string]string{"X-Kapsora-App": "provider"})
		if status != http.StatusOK {
			t.Fatalf("metadata page %d: status=%d body=%v", page, status, body)
		}
		items, ok := body["items"].([]any)
		if !ok {
			t.Fatalf("metadata page missing items: %v", body)
		}
		for _, raw := range items {
			item := raw.(map[string]any)
			id := item["id"].(string)
			if id == ids[1] || item["providerOrganizationId"] != a.String() {
				t.Fatalf("foreign metadata in page %d: %v", page, item)
			}
			seen[id] = true
		}
		cursor, _ = body["nextCursor"].(string)
		if cursor == "" {
			break
		}
	}
	if len(seen) != 2 || !seen[ids[0]] || !seen[ids[2]] {
		t.Fatalf("metadata pagination missed allowed rows: seen=%v", seen)
	}
	status, body, _ := p.request("reportreadA", http.MethodGet, base+"?mine=true", nil,
		map[string]string{"X-Kapsora-App": "provider"})
	if status != http.StatusOK || len(body["items"].([]any)) != 0 {
		t.Fatalf("mine=true included another requester's exports: status=%d body=%v", status, body)
	}
}

// This pilot wires the real report/document adapters and an in-memory object store, so
// the export path and the document path see the same finished file.
func reportAuthorityReadyPilot(t *testing.T) (*hf013nPilot, *reportapp.Service) {
	t.Helper()
	p := newHF013nPilot(t)
	cursors, err := httpx.NewCursorCodec([]byte("report-ready-authority-review-key"))
	if err != nil {
		t.Fatal(err)
	}
	documents, err := documentapp.New(documentapp.Deps{Pool: p.h.App,
		Repo: documentpg.New(), Store: objectstore.NewMemory(), Audit: auditpg.New(),
		Cursors: cursors, Logger: p.logger})
	if err != nil {
		t.Fatal(err)
	}
	reports, err := reportapp.New(reportapp.Deps{Pool: p.h.App, Repo: reportpg.New(),
		Documents: reportgw.NewDocuments(documents), Audit: auditpg.New(),
		Cursors: cursors, Logger: p.logger, RefreshExportContext: p.ident.currentExportContext})
	if err != nil {
		t.Fatal(err)
	}
	p.router = newRouter(routerDeps{cfg: p.cfg, pool: p.h.App, logger: p.logger,
		ident: p.ident, reports: reports, documents: documents,
		limiter: ratelimit.NewPostgres(p.h.App)})
	return p, reports
}

func reportAuthorityRender(t *testing.T, p *hf013nPilot, reports *reportapp.Service, id uuid.UUID) uuid.UUID {
	t.Helper()
	payload, err := json.Marshal(map[string]any{"exportId": id})
	if err != nil {
		t.Fatal(err)
	}
	if err := reports.HandleExportRequested(context.Background(), outbox.Delivery{
		TenantID: uuid.NullUUID{UUID: p.tenant, Valid: true}, AggregateType: "EXPORT",
		AggregateID: id, Type: reportapp.ExportRequestedEvent, Payload: payload,
	}); err != nil {
		t.Fatal(err)
	}
	var doc uuid.UUID
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT document_id FROM report.export WHERE tenant_id=$1 AND id=$2 AND status='READY'`,
		p.tenant, id).Scan(&doc); err != nil {
		t.Fatalf("export not ready: %v", err)
	}
	return doc
}

func TestReportExportAuthorityDirectDocumentTracksExport(t *testing.T) {
	p, reports := reportAuthorityReadyPilot(t)
	a := p.h.CreateTenantOrganization(p.tenant, "Claim provider A", "PROVIDER")
	b := p.h.CreateTenantOrganization(p.tenant, "Claim provider B", "PROVIDER")
	p.grant(p.tenant, p.actors["maker"].member, "REPORT_CLAIMS_MAKER",
		[]string{"report.export", "report.export.sensitive", "report.read", "document.read"})
	status, created := reportExportCreate(p, "maker", "CLAIMS", &a, "direct-document-claims")
	if status != http.StatusAccepted {
		t.Fatalf("create claims export: status=%d body=%v", status, created)
	}
	id := uuid.MustParse(created["id"].(string))
	doc := reportAuthorityRender(t, p, reports, id)
	unrelated := p.grant(p.tenant, p.actors["maker"].member, "REPORT_UNRELATED_B", []string{"report.read"})
	p.h.AdminExec(`UPDATE iam.access_grant SET scope_type='ORGANIZATION',scope_id=$1 WHERE id=$2`, b, unrelated)
	if status, body, _ := p.request("maker", http.MethodPost,
		"/api/v1/exports/"+id.String()+"/download", nil,
		map[string]string{"X-Kapsora-App": "backoffice"}); status != http.StatusOK || body["url"] == "" {
		t.Fatalf("tenant export grant narrowed by unrelated B scope on report download: status=%d body=%v", status, body)
	}
	if status, body, _ := p.request("maker", http.MethodPost,
		"/api/v1/documents/"+doc.String()+"/download", nil,
		map[string]string{"X-Kapsora-App": "backoffice"}); status != http.StatusOK || body["url"] == "" {
		t.Fatalf("tenant export grant narrowed by unrelated B scope on direct document: status=%d body=%v", status, body)
	}
	grantA, roleA := p.scopedConsumerActor("reportdirect", a, b, "report.export", "document.read")
	var sensitiveB uuid.UUID
	if err := p.h.Admin.QueryRow(context.Background(), `INSERT INTO iam.role(tenant_id,code,name)
		VALUES($1,'REPORT_DIRECT_SENSITIVE_B','Direct sensitive B') RETURNING id`, p.tenant).Scan(&sensitiveB); err != nil {
		t.Fatal(err)
	}
	p.h.AdminExec(`INSERT INTO iam.role_permission(tenant_id,role_id,permission_code) VALUES($1,$2,'report.export.sensitive')`, p.tenant, sensitiveB)
	p.h.AdminExec(`UPDATE iam.access_grant SET role_id=$1 WHERE tenant_id=$2 AND tenant_membership_id=$3 AND scope_id=$4`,
		sensitiveB, p.tenant, p.actors["reportdirect"].member, b)
	download := func() (int, map[string]any) {
		t.Helper()
		status, body, _ := p.request("reportdirect", http.MethodPost,
			"/api/v1/documents/"+doc.String()+"/download", nil,
			map[string]string{"X-Kapsora-App": "provider"})
		return status, body
	}
	if status, body := download(); status == http.StatusOK {
		t.Fatalf("direct CLAIMS document borrowed B sensitive scope: status=%d body=%v", status, body)
	}
	// A legacy link with no required permission cannot bypass the export's own grant.
	p.h.AdminExec(`UPDATE document.link SET required_permission=NULL WHERE tenant_id=$1 AND object_id=$2 AND aggregate_type='EXPORT'`, p.tenant, doc)
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, grantA)
	if status, body := download(); status == http.StatusOK {
		t.Fatalf("legacy link bypassed revoked export grant: status=%d body=%v", status, body)
	}
	p.restoreScopedGrant(p.actors["reportdirect"].member, roleA, a)
	p.h.AdminExec(`INSERT INTO iam.role_permission(tenant_id,role_id,permission_code) VALUES($1,$2,'report.export.sensitive')`, p.tenant, roleA)
	status, readyTicket := download()
	if status != http.StatusOK || readyTicket["url"] != "/api/v1/documents/"+doc.String()+"/bytes" {
		t.Fatalf("aligned direct document grant denied: status=%d body=%v", status, readyTicket)
	}
	retainedRoute := readyTicket["url"].(string)
	if bytes := documentAuthorityReviewRaw(p, "reportdirect", http.MethodGet, retainedRoute, nil,
		map[string]string{"X-Kapsora-App": "provider"}); bytes.Code != http.StatusOK || bytes.Body.Len() == 0 {
		t.Fatalf("authorized export byte route status=%d", bytes.Code)
	}
	p.h.AdminExec(`UPDATE document.link SET aggregate_id=$1 WHERE tenant_id=$2 AND object_id=$3 AND aggregate_type='EXPORT'`,
		uuid.New(), p.tenant, doc)
	if status, body := download(); status == http.StatusOK {
		t.Fatalf("wrong export link issued direct document URL: %v", body)
	}
	p.h.AdminExec(`UPDATE document.link SET aggregate_id=$1 WHERE tenant_id=$2 AND object_id=$3 AND aggregate_type='EXPORT'`,
		id, p.tenant, doc)
	wideStatus, wide := reportExportCreate(p, "maker", "SETTLEMENTS", nil, "direct-tenant-wide")
	if wideStatus != http.StatusAccepted {
		t.Fatalf("create tenant-wide export: status=%d body=%v", wideStatus, wide)
	}
	wideID := uuid.MustParse(wide["id"].(string))
	wideDoc := reportAuthorityRender(t, p, reports, wideID)
	p.h.AdminExec(`UPDATE document.link SET required_permission=NULL WHERE tenant_id=$1 AND object_id=$2 AND aggregate_type='EXPORT'`, p.tenant, wideDoc)
	if status, body, _ := p.request("reportdirect", http.MethodPost,
		"/api/v1/documents/"+wideDoc.String()+"/download", nil,
		map[string]string{"X-Kapsora-App": "provider"}); status == http.StatusOK {
		t.Fatalf("legacy tenant-wide export document accepted organization grant: %v", body)
	}
	p.h.AdminExec(`UPDATE report.export SET requested_at=clock_timestamp()-interval '48 hours',
		expires_at=clock_timestamp()-interval '1 second' WHERE tenant_id=$1 AND id=$2`, p.tenant, id)
	if status, body := download(); status == http.StatusOK {
		t.Fatalf("direct document issued URL after export expiry before purge: %v", body)
	}
	if bytes := documentAuthorityReviewRaw(p, "reportdirect", http.MethodGet, retainedRoute, nil,
		map[string]string{"X-Kapsora-App": "provider"}); bytes.Code == http.StatusOK {
		t.Fatal("retained byte route outlived persisted export expiry")
	}
	var success int
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM audit.access_event WHERE tenant_id=$1 AND resource_type='DOCUMENT' AND resource_id=$2 AND outcome='SUCCESS'`,
		p.tenant, doc).Scan(&success); err != nil {
		t.Fatal(err)
	}
	if success != 4 {
		t.Fatalf("denied direct document requests logged successes: count=%d", success)
	}
}

func TestReportExportAuthorityDownloadReceiptChecksCurrentGrantAndExpiry(t *testing.T) {
	p, reports := reportAuthorityReadyPilot(t)
	a := p.h.CreateTenantOrganization(p.tenant, "Download provider A", "PROVIDER")
	b := p.h.CreateTenantOrganization(p.tenant, "Download provider B", "PROVIDER")
	p.grant(p.tenant, p.actors["maker"].member, "REPORT_DOWNLOAD_MAKER", []string{"report.export"})
	status, created := reportExportCreate(p, "maker", "SETTLEMENTS", &a, "download-seed-A")
	if status != http.StatusAccepted {
		t.Fatalf("create A export: status=%d body=%v", status, created)
	}
	id := uuid.MustParse(created["id"].(string))
	reportAuthorityRender(t, p, reports, id)
	grantA, exportRole := p.scopedConsumerActor("reportdown", a, b, "report.export")
	var readB uuid.UUID
	if err := p.h.Admin.QueryRow(context.Background(), `INSERT INTO iam.role(tenant_id,code,name)
		VALUES($1,'REPORT_DOWNLOAD_READ_B','Read B') RETURNING id`, p.tenant).Scan(&readB); err != nil {
		t.Fatal(err)
	}
	p.h.AdminExec(`INSERT INTO iam.role_permission(tenant_id,role_id,permission_code) VALUES($1,$2,'report.read')`, p.tenant, readB)
	p.h.AdminExec(`UPDATE iam.access_grant SET role_id=$1 WHERE tenant_id=$2 AND tenant_membership_id=$3 AND scope_id=$4`,
		readB, p.tenant, p.actors["reportdown"].member, b)
	path := "/api/v1/exports/" + id.String() + "/download"
	request := func(key string) (int, map[string]any, http.Header) {
		t.Helper()
		headers := map[string]string{"X-Kapsora-App": "provider"}
		if key != "" {
			headers["Idempotency-Key"] = key
		}
		return p.request("reportdown", http.MethodPost, path, nil, headers)
	}
	if status, body, _ := request(""); status != http.StatusOK || body["downloadCount"] != float64(1) {
		t.Fatalf("fresh no-key download failed: status=%d body=%v", status, body)
	}
	status, receipt, _ := request("download-receipt-A")
	if status != http.StatusOK || receipt["downloadCount"] != float64(2) || receipt["url"] == "" {
		t.Fatalf("keyed download failed: status=%d body=%v", status, receipt)
	}
	status, replay, headers := request("download-receipt-A")
	if status != http.StatusOK || headers.Get("Idempotent-Replayed") != "true" || !reflect.DeepEqual(replay, receipt) {
		t.Fatalf("fresh keyed replay changed receipt: status=%d body=%v headers=%v", status, replay, headers)
	}
	if status, body, _ := p.request("reportdown", http.MethodPost, path, nil,
		map[string]string{"X-Kapsora-App": "backoffice", "Idempotency-Key": "download-receipt-A"}); status == http.StatusOK {
		t.Fatalf("wrong app recovered provider download receipt: %v", body)
	}
	if status, body, _ := p.request("reportdown", http.MethodPost, path, nil,
		map[string]string{"X-Tenant-ID": p.other.String(), "X-Kapsora-App": "provider", "Idempotency-Key": "download-receipt-A"}); status == http.StatusOK {
		t.Fatalf("wrong tenant recovered download receipt: %v", body)
	}
	claimLock, err := p.h.Admin.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = claimLock.Rollback(context.Background()) }()
	if _, err := claimLock.Exec(context.Background(), `DELETE FROM system.idempotency_record
		WHERE tenant_id=$1 AND actor_id=$2 AND command_code='report.export.download' AND idempotency_key='download-receipt-A'`,
		p.tenant, p.actors["reportdown"].id); err != nil {
		t.Fatal(err)
	}
	type replayResult struct {
		status int
		body   map[string]any
	}
	blockedReplay := make(chan replayResult, 1)
	go func() {
		code, body, _ := request("download-receipt-A")
		blockedReplay <- replayResult{status: code, body: body}
	}()
	waiting := false
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		var n int
		if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM pg_stat_activity
			WHERE datname=current_database() AND pid<>pg_backend_pid() AND wait_event_type='Lock'
			  AND query ILIKE '%system.idempotency_record%'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			waiting = true
			break
		}
		select {
		case result := <-blockedReplay:
			t.Fatalf("cached replay completed before idempotency lock released: status=%d body=%v", result.status, result.body)
		default:
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !waiting {
		t.Fatal("cached replay never reached an observable PostgreSQL idempotency lock wait")
	}
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, grantA)
	if err := claimLock.Rollback(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case result := <-blockedReplay:
		if result.status == http.StatusOK {
			t.Fatalf("stale cached replay returned URL after idempotency lock wait: %v", result.body)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("cached replay did not finish after idempotency lock release")
	}
	if status, body, _ := request("download-receipt-A"); status == http.StatusOK {
		t.Fatalf("revoked export grant retrieved cached download URL: %v", body)
	}
	if status, body, _ := request(""); status == http.StatusOK {
		t.Fatalf("revoked export grant issued fresh download URL: %v", body)
	}
	var count, successes int
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT download_count FROM report.export WHERE tenant_id=$1 AND id=$2`, p.tenant, id).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM audit.access_event WHERE tenant_id=$1 AND resource_type='EXPORT' AND resource_id=$2 AND outcome='SUCCESS'`,
		p.tenant, id).Scan(&successes); err != nil {
		t.Fatal(err)
	}
	if count != 2 || successes != 2 {
		t.Fatalf("denied/replayed downloads changed count or success audit: count=%d success=%d", count, successes)
	}
	p.restoreScopedGrant(p.actors["reportdown"].member, exportRole, a)
	status, restored, headers := request("download-receipt-A")
	if status != http.StatusOK || headers.Get("Idempotent-Replayed") != "true" || !reflect.DeepEqual(restored, receipt) {
		t.Fatalf("restored exact receipt changed: status=%d body=%v headers=%v", status, restored, headers)
	}
	p.h.AdminExec(`UPDATE report.export SET requested_at=clock_timestamp()-interval '48 hours',
		expires_at=clock_timestamp()-interval '1 second' WHERE tenant_id=$1 AND id=$2`, p.tenant, id)
	if status, body, _ := request("download-receipt-A"); status == http.StatusOK {
		t.Fatalf("expired export replayed cached URL: %v", body)
	}
}

func TestReportExportAuthorityDownloadRechecksAfterPostgresLockWait(t *testing.T) {
	p, reports := reportAuthorityReadyPilot(t)
	a := p.h.CreateTenantOrganization(p.tenant, "Locked provider A", "PROVIDER")
	b := p.h.CreateTenantOrganization(p.tenant, "Locked provider B", "PROVIDER")
	p.grant(p.tenant, p.actors["maker"].member, "REPORT_LOCK_MAKER", []string{"report.export"})
	status, created := reportExportCreate(p, "maker", "SETTLEMENTS", &a, "lock-create-A")
	if status != http.StatusAccepted {
		t.Fatalf("create locked export: status=%d body=%v", status, created)
	}
	id := uuid.MustParse(created["id"].(string))
	reportAuthorityRender(t, p, reports, id)
	grantA, _ := p.scopedConsumerActor("reportlock", a, b, "report.export")
	lock, err := p.h.Admin.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Rollback(context.Background()) }()
	if _, err := lock.Exec(context.Background(), `UPDATE report.export SET download_count=download_count WHERE tenant_id=$1 AND id=$2`, p.tenant, id); err != nil {
		t.Fatal(err)
	}
	type response struct {
		status int
		body   map[string]any
	}
	done := make(chan response, 1)
	go func() {
		code, body, _ := p.request("reportlock", http.MethodPost,
			"/api/v1/exports/"+id.String()+"/download", nil,
			map[string]string{"X-Kapsora-App": "provider"})
		done <- response{status: code, body: body}
	}()
	waiting := false
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var n int
		if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM pg_stat_activity
			WHERE datname=current_database() AND pid<>pg_backend_pid() AND wait_event_type='Lock'
			  AND query ILIKE '%report.export%'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			waiting = true
			break
		}
		select {
		case result := <-done:
			t.Fatalf("download completed before row lock released: status=%d body=%v", result.status, result.body)
		default:
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !waiting {
		t.Fatal("download never reached an observable PostgreSQL export row lock wait")
	}
	p.h.AdminExec(`UPDATE iam.access_grant SET valid_period=tstzrange(lower(valid_period),clock_timestamp(),'[)') WHERE id=$1`, grantA)
	if err := lock.Commit(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case result := <-done:
		if result.status == http.StatusOK {
			t.Fatalf("stale pre-wait grant issued URL after revocation: %v", result.body)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("download did not finish after releasing export row lock")
	}
	var count, successes int
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT download_count FROM report.export WHERE tenant_id=$1 AND id=$2`, p.tenant, id).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if err := p.h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM audit.access_event WHERE tenant_id=$1 AND resource_type='EXPORT' AND resource_id=$2 AND outcome='SUCCESS'`,
		p.tenant, id).Scan(&successes); err != nil {
		t.Fatal(err)
	}
	if count != 0 || successes != 0 {
		t.Fatalf("stale lock-wait download had effects: count=%d success=%d", count, successes)
	}
}
