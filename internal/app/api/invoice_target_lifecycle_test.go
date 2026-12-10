package api

import (
	"bytes"
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/billing/domain"
)

func TestInvoiceTargetEveryNonDraftStatusFreezesGenericLinks(t *testing.T) {
	for _, status := range domain.Statuses {
		if status == domain.StatusDraft {
			continue
		}
		t.Run(status, func(t *testing.T) {
			f := newInvoiceTargetReviewFixture(t)
			first := f.linkRequest(f.invoiceA, "SUPPORTING_DOCUMENT", uuid.NewString())
			if first.Code != http.StatusCreated {
				t.Fatalf("draft link: %d %s", first.Code, first.Body.String())
			}
			link := hf013nID(t, documentAuthorityReviewJSON(t, first), "id")
			f.p.h.AdminExec(`UPDATE billing.invoice SET status=$3,submitted_at=clock_timestamp()
				WHERE tenant_id=$1 AND id=$2`, f.p.tenant, f.invoiceA, status)
			beforeLinks, beforeAudits := f.mutationEffects(t)
			created := f.linkRequest(f.invoiceA, "OTHER_DOCUMENT", uuid.NewString())
			removed := f.unlinkRequest(link)
			for name, response := range map[string]struct {
				code int
				body []byte
			}{
				"link":   {created.Code, created.Body.Bytes()},
				"unlink": {removed.Code, removed.Body.Bytes()},
			} {
				if response.code != http.StatusConflict ||
					!bytes.Contains(response.body, []byte(`"INVOICE_FROZEN"`)) {
					t.Fatalf("%s on %s: status=%d body=%s", name, status, response.code, response.body)
				}
			}
			if links, audits := f.mutationEffects(t); links != beforeLinks || audits != beforeAudits {
				t.Fatalf("%s mutation effects before=(%d,%d) after=(%d,%d)",
					status, beforeLinks, beforeAudits, links, audits)
			}
		})
	}
}

func TestInvoiceTargetPendingSourceAndCorrectionDraft(t *testing.T) {
	f := newInvoiceTargetReviewFixture(t)
	f.p.h.AdminExec(`UPDATE document.object SET scan_status='PENDING',bucket='quarantine'
		WHERE tenant_id=$1 AND id=$2`, f.p.tenant, f.source)
	pending := f.linkRequest(f.invoiceA, "SUPPORTING_DOCUMENT", uuid.NewString())
	if pending.Code != http.StatusCreated {
		t.Fatalf("pending source link: status=%d body=%s", pending.Code, pending.Body.String())
	}
	f.p.h.AdminExec(`UPDATE billing.invoice SET status='RETURNED',submitted_at=clock_timestamp()
		WHERE tenant_id=$1 AND id=$2`, f.p.tenant, f.invoiceA)
	old := f.linkRequest(f.invoiceA, "OTHER_DOCUMENT", uuid.NewString())
	if old.Code != http.StatusConflict || documentAuthorityReviewJSON(t, old)["code"] != "INVOICE_FROZEN" {
		t.Fatalf("returned source invoice became editable: %d %s", old.Code, old.Body.String())
	}
	body := invoiceDocumentReviewBody(f.providerA, "IT-CORRECTION-"+uuid.NewString()[:8])
	body["supersedesInvoiceId"] = f.invoiceA.String()
	status, result, _ := f.p.request("maker", http.MethodPost, "/api/v1/invoices/", body,
		map[string]string{"X-Kapsora-App": "backoffice", "Idempotency-Key": uuid.NewString()})
	if status != http.StatusCreated {
		t.Fatalf("correction create: status=%d body=%v", status, result)
	}
	correction := hf013nID(t, result, "id")
	linked := f.linkRequest(correction, "OTHER_DOCUMENT", uuid.NewString())
	if linked.Code != http.StatusCreated {
		t.Fatalf("new correction draft link: status=%d body=%s", linked.Code, linked.Body.String())
	}
	var persisted string
	if err := f.p.h.Admin.QueryRow(context.Background(), `SELECT status FROM billing.invoice
		WHERE tenant_id=$1 AND id=$2 AND supersedes_invoice_id=$3`, f.p.tenant, correction, f.invoiceA).Scan(&persisted); err != nil || persisted != domain.StatusDraft {
		t.Fatalf("correction status=%q err=%v", persisted, err)
	}
}
