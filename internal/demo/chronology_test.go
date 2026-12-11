package demo

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

// assertDemoChronology checks that the demo world tells one story in one order: nothing is
// created after it was sent, sent after it was decided, decided after it was approved or approved
// after it was paid; a document is never younger than the record it was attached to; an icmal is
// sent and decided after the month it bills has ended; and nothing happened after the moment the
// world was handed over. Each rule is a query for its violations, so a failure names the rule and
// how many rows broke it.
//
//nolint:funlen // one list of rules, read in order
func assertDemoChronology(t *testing.T, h *dbtest.Harness) {
	t.Helper()
	ctx, cancel := h.Ctx()
	defer cancel()
	var tenantA uuid.UUID
	if err := h.Admin.QueryRow(ctx,
		`SELECT id FROM platform.tenant WHERE code = 'DEMO_A'`).Scan(&tenantA); err != nil {
		t.Fatalf("find DEMO_A: %v", err)
	}
	rules := []struct{ rule, sql string }{
		// Requests: made, then sent; the first version is the one that was sent.
		{"a request was sent before it was made, or after now", `
			SELECT count(*) FROM service.service_request
			 WHERE tenant_id = $1
			   AND (created_at > submitted_at OR created_at > now() OR submitted_at > now()
			        OR closed_at < submitted_at)`},
		{"a request version was made before its request, after it was sent, or after now", `
			SELECT count(*) FROM service.service_request_version v
			  JOIN service.service_request r ON r.tenant_id = v.tenant_id AND r.id = v.service_request_id
			 WHERE v.tenant_id = $1
			   AND (v.created_at < r.created_at OR v.created_at > now()
			        OR (v.version_no = 1 AND v.created_at > r.submitted_at))`},
		// Claims: the care first, then the claim, then its submission.
		{"a claim was raised before its last service day, after it was submitted, or after now", `
			SELECT count(*) FROM claim.claim c
			 WHERE c.tenant_id = $1
			   AND ((c.created_at AT TIME ZONE 'UTC')::date < c.service_date_to
			        OR c.created_at > now()
			        OR EXISTS (SELECT 1 FROM claim.claim_version v
			                    WHERE v.tenant_id = c.tenant_id AND v.claim_id = c.id
			                      AND v.submitted_at < c.created_at))`},
		// Invoices: dated on the day they were entered, sent after, and billing care given before.
		{"an invoice was entered before its date, sent before it was entered, or after now", `
			SELECT count(*) FROM billing.invoice
			 WHERE tenant_id = $1
			   AND ((created_at AT TIME ZONE 'UTC')::date < invoice_date
			        OR created_at > submitted_at OR created_at > now() OR submitted_at > now())`},
		{"an invoice bills a claim for care after the invoice's date, or a claim raised after it was sent", `
			SELECT count(*) FROM billing.invoice_claim ic
			  JOIN billing.invoice i ON i.tenant_id = ic.tenant_id AND i.id = ic.invoice_id
			  JOIN claim.claim c ON c.tenant_id = ic.tenant_id AND c.id = ic.claim_id
			 WHERE ic.tenant_id = $1 AND ic.active
			   AND (c.service_date_to > i.invoice_date OR c.created_at > i.submitted_at)`},
		// Icmals: opened, sent after the month they bill, decided after they were sent.
		{"an icmal was sent before it was opened, decided before it was sent, or after now", `
			SELECT count(*) FROM billing.batch
			 WHERE tenant_id = $1
			   AND (created_at > submitted_at OR submitted_at > decided_at
			        OR created_at > now() OR submitted_at > now() OR decided_at > now())`},
		{"an icmal was sent or decided inside the month it bills", `
			SELECT count(*) FROM billing.batch
			 WHERE tenant_id = $1
			   AND ((submitted_at AT TIME ZONE 'UTC')::date <= period_to
			        OR (decided_at AT TIME ZONE 'UTC')::date <= period_to)`},
		{"an icmal carries an invoice dated outside its month, or sent after the icmal was", `
			SELECT count(*) FROM billing.batch_invoice bi
			  JOIN billing.batch b ON b.tenant_id = bi.tenant_id AND b.id = bi.batch_id
			  JOIN billing.invoice i ON i.tenant_id = bi.tenant_id AND i.id = bi.invoice_id
			 WHERE bi.tenant_id = $1 AND bi.active
			   AND (i.invoice_date NOT BETWEEN b.period_from AND b.period_to
			        OR i.submitted_at > b.submitted_at)`},
		{"an invoice of an icmal was answered before the icmal was sent or after it was decided", `
			SELECT count(*) FROM billing.batch_invoice bi
			  JOIN billing.batch b ON b.tenant_id = bi.tenant_id AND b.id = bi.batch_id
			 WHERE bi.tenant_id = $1
			   AND (bi.decided_at < b.submitted_at OR bi.decided_at > b.decided_at
			        OR bi.decided_at > now())`},
		// Settlements and payments: the decision, then the settlement, its approval, the money.
		{"a settlement was opened before its icmal was decided, approved before it was opened, or after now", `
			SELECT count(*) FROM billing.settlement s
			  JOIN billing.batch b ON b.tenant_id = s.tenant_id AND b.id = s.batch_id
			 WHERE s.tenant_id = $1
			   AND (s.created_at < b.decided_at OR s.created_at > s.approved_at
			        OR s.created_at > now() OR s.approved_at > now())`},
		{"a payment was entered before the bank paid it, before its settlement was approved, or after now", `
			SELECT count(*) FROM billing.payment_record p
			  JOIN billing.settlement s ON s.tenant_id = p.tenant_id AND s.id = p.settlement_id
			 WHERE p.tenant_id = $1
			   AND (p.paid_at > p.created_at OR p.paid_at < s.approved_at
			        OR p.created_at > now() OR p.paid_at > now())`},
		// Reimbursements: the request, the receipt and the reimbursement, then its submission.
		{"a reimbursement was sent before it was made, made before its request, or after now", `
			SELECT count(*) FROM billing.reimbursement r
			  JOIN service.service_request q ON q.tenant_id = r.tenant_id AND q.id = r.service_request_id
			 WHERE r.tenant_id = $1
			   AND (r.created_at > r.submitted_at OR q.created_at > r.created_at
			        OR r.created_at > now() OR r.submitted_at > now())`},
		// Documents: stored when their record was made, never after it.
		{"a document was stored after now or uploaded before it was stored", `
			SELECT count(*) FROM document.object
			 WHERE tenant_id = $1 AND (created_at > now() OR uploaded_at < created_at)`},
		{"an invoice's file is younger than the invoice", `
			SELECT count(*) FROM billing.invoice i
			  JOIN document.object o ON o.tenant_id = i.tenant_id AND o.id = i.document_id
			 WHERE i.tenant_id = $1 AND o.created_at > i.created_at`},
		{"a receipt is younger than its reimbursement", `
			SELECT count(*) FROM billing.reimbursement r
			  JOIN document.object o ON o.tenant_id = r.tenant_id AND o.id = r.receipt_document_id
			 WHERE r.tenant_id = $1 AND o.created_at > r.created_at`},
		{"a report's file is younger than the report's submission", `
			SELECT count(*) FROM document.link l
			  JOIN document.object o ON o.tenant_id = l.tenant_id AND o.id = l.object_id
			  JOIN health.medical_report m ON m.tenant_id = l.tenant_id AND m.id = l.aggregate_id
			 WHERE l.tenant_id = $1 AND l.aggregate_type = 'MEDICAL_REPORT'
			   AND o.created_at > m.submitted_at`},
		{"a report was reviewed before it was submitted, or after now", `
			SELECT count(*) FROM health.medical_report
			 WHERE tenant_id = $1 AND (reviewed_at < submitted_at OR reviewed_at > now())`},
		// Work items: raised by their record, then taken, then closed; due by the SLA.
		{"a work item was taken or closed before it was raised, or raised after now", `
			SELECT count(*) FROM workflow.work_item
			 WHERE tenant_id = $1
			   AND (assigned_at < created_at OR completed_at < created_at OR created_at > now()
			        OR due_at <> created_at + make_interval(mins => sla_minutes_snapshot))`},
		{"an icmal's review item was not raised when the icmal was sent", `
			SELECT count(*) FROM workflow.work_item i
			  JOIN billing.batch b ON b.tenant_id = i.tenant_id AND b.id = i.aggregate_id
			 WHERE i.tenant_id = $1 AND i.aggregate_type = 'BATCH'
			   AND (i.created_at <> b.submitted_at OR i.completed_at <> b.decided_at)`},
		// Office hours: an event of a past day of the story is never stamped at midnight UTC,
		// which a screen in Türkiye shows as 03:00. Today's events are left out: they are
		// dated a little before the hand-over, and a seed run in the small hours puts them at
		// the start of the day rather than on the day before.
		{"a past event of the story is stamped at midnight UTC", `
			SELECT count(*) FROM (
			    SELECT submitted_at AS t FROM billing.batch WHERE tenant_id = $1
			    UNION ALL SELECT decided_at FROM billing.batch WHERE tenant_id = $1
			    UNION ALL SELECT decided_at FROM billing.batch_invoice WHERE tenant_id = $1
			    UNION ALL SELECT created_at FROM billing.settlement WHERE tenant_id = $1
			    UNION ALL SELECT approved_at FROM billing.settlement WHERE tenant_id = $1
			    UNION ALL SELECT paid_at FROM billing.payment_record WHERE tenant_id = $1
			    UNION ALL SELECT created_at FROM billing.invoice WHERE tenant_id = $1
			    UNION ALL SELECT created_at FROM claim.claim WHERE tenant_id = $1
			    UNION ALL SELECT created_at FROM service.service_request WHERE tenant_id = $1
			    UNION ALL SELECT valid_from FROM service.authorization WHERE tenant_id = $1
			    UNION ALL SELECT opened_at FROM health.health_case WHERE tenant_id = $1
			) e
			 WHERE t IS NOT NULL AND (t AT TIME ZONE 'UTC')::date < (now() AT TIME ZONE 'UTC')::date
			   AND (t AT TIME ZONE 'UTC')::time = '00:00'`},
		{"an authorization is not valid to the end of a day in Türkiye", `
			SELECT count(*) FROM service.authorization
			 WHERE tenant_id = $1 AND (valid_to AT TIME ZONE 'UTC')::time <> '20:59:59'`},
		// The demo member's case is opened after the visit it is about was asked for.
		{"an outpatient case was opened before the person's first request was sent", `
			SELECT count(*) FROM health.health_case c
			 WHERE c.tenant_id = $1 AND c.case_type = 'OUTPATIENT'
			   AND c.opened_at < (SELECT min(r.submitted_at) FROM service.service_request r
			                       WHERE r.tenant_id = c.tenant_id AND r.person_id = c.person_id)`},
		// The reviewer opens a reimbursement and sees the receipt it was filed with, linked to
		// its request, and the service and provider it names.
		{"a reimbursement whose receipt is not linked to its request, or names no service or provider", `
			SELECT count(*) FROM billing.reimbursement b
			  LEFT JOIN catalog.service_definition sd
			    ON sd.tenant_id = b.tenant_id AND sd.id = b.service_definition_id
			  LEFT JOIN directory.tenant_organization pt
			    ON pt.tenant_id = b.tenant_id AND pt.id = b.provider_organization_id
			 WHERE b.tenant_id = $1
			   AND (sd.id IS NULL OR pt.id IS NULL OR NOT EXISTS (
			        SELECT 1 FROM document.link l
			         WHERE l.tenant_id = b.tenant_id AND l.object_id = b.receipt_document_id
			           AND l.aggregate_type = 'SERVICE_REQUEST' AND l.aggregate_id = b.service_request_id
			           AND l.document_type_code = 'RECEIPT'))`},
	}
	for _, r := range rules {
		var n int
		if err := h.Admin.QueryRow(ctx, r.sql, tenantA).Scan(&n); err != nil {
			t.Fatalf("%s: %v", r.rule, err)
		}
		if n != 0 {
			t.Errorf("chronology: %s (%d rows)", r.rule, n)
		}
	}
}

// assertDemoCardNames holds the login screen's demo account cards to the seeded accounts: every
// account a card offers is one the panel demo lets in, and the name on the card is the name the
// header shows once that account has signed in.
func assertDemoCardNames(t *testing.T, h *dbtest.Harness) {
	t.Helper()
	source, err := os.ReadFile(filepath.Join("..", "..", "web", "packages", "ui", "src", "DemoAccounts.tsx"))
	if err != nil {
		t.Fatalf("read the demo account cards: %v", err)
	}
	cards := map[string]string{}
	for _, m := range regexp.MustCompile(`username:\s*'([^']+)',\s*name:\s*'([^']+)'`).
		FindAllStringSubmatch(string(source), -1) {
		cards[m[1]] = m[2]
	}
	var carded, panel []string
	for username := range cards {
		carded = append(carded, username)
	}
	for username := range panelDemoUsernames {
		panel = append(panel, username)
	}
	sort.Strings(carded)
	sort.Strings(panel)
	if len(carded) != len(panel) {
		t.Fatalf("the cards offer %v; the panel demo lets in %v", carded, panel)
	}
	for i := range carded {
		if carded[i] != panel[i] {
			t.Fatalf("the cards offer %v; the panel demo lets in %v", carded, panel)
		}
	}

	ctx, cancel := h.Ctx()
	defer cancel()
	for username, card := range cards {
		var name string
		if err := h.Admin.QueryRow(ctx, `
			SELECT display_name FROM iam.actor
			 WHERE identity_issuer = 'kapsora' AND identity_subject = $1`, username).Scan(&name); err != nil {
			t.Fatalf("read the name of %s: %v", username, err)
		}
		if card != name {
			t.Errorf("the card of %s says %q but the header will say %q", username, card, name)
		}
	}
}
