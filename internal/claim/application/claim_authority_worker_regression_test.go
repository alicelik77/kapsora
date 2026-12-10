package application_test

import (
	"context"
	"testing"
)

// Worker deliveries have no interactive claim grant. Their explicit tenant and
// locked booking contract must still create exactly one fee, including redelivery.
func TestClaimAuthorityWorkerFeeRedeliveryKeepsTrustedContract(t *testing.T) {
	for _, kind := range []string{"no_show", "penalised_cancel", "free_cancel"} {
		t.Run(kind, func(t *testing.T) {
			f := newFixture(t)
			status := "CANCELLED"
			if kind == "no_show" {
				status = "NO_SHOW"
			}
			booking := f.seedBooking(t, "BK-20260610-AUTHFEE1", status, threeNights(), nil)
			free := kind == "free_cancel"
			if kind == "no_show" {
				f.seedNoShow(t, booking.bookingID, "CONFIRMED", "800", "600", "200")
			} else if free {
				f.seedCancellation(t, booking.bookingID, true, "0", "0", "0")
			} else {
				f.seedCancellation(t, booking.bookingID, false, "800", "600", "200")
			}
			delivery := f.delivery(t, booking.bookingID, map[string]any{"free": free})
			for i := 0; i < 3; i++ {
				var err error
				if kind == "no_show" {
					err = f.claims.HandleBookingNoShowConfirmed(context.Background(), delivery)
				} else {
					err = f.claims.HandleBookingCancelled(context.Background(), delivery)
				}
				if err != nil {
					t.Fatalf("delivery %d: %v", i+1, err)
				}
			}
			wantClaims := 1
			if free {
				wantClaims = 0
			}
			if got := f.countClaimsFor(t, booking.bookingID); got != wantClaims {
				t.Fatalf("claims after redelivery = %d, want %d", got, wantClaims)
			}
			if free {
				return
			}
			ctx, cancel := f.h.Ctx()
			defer cancel()
			var versions, lines, decisions, adjustments int
			var total string
			err := f.h.Admin.QueryRow(ctx, `
                SELECT
                  (SELECT count(*) FROM claim.claim_version v WHERE v.tenant_id=c.tenant_id AND v.claim_id=c.id),
                  (SELECT count(*) FROM claim.claim_line l JOIN claim.claim_version v ON v.tenant_id=l.tenant_id AND v.id=l.version_id WHERE v.claim_id=c.id),
                  (SELECT count(*) FROM claim.line_decision d JOIN claim.claim_line l ON l.tenant_id=d.tenant_id AND l.id=d.line_id JOIN claim.claim_version v ON v.tenant_id=l.tenant_id AND v.id=l.version_id WHERE v.claim_id=c.id),
                  (SELECT count(*) FROM claim.adjustment a WHERE a.tenant_id=c.tenant_id AND a.claim_id=c.id),
                  (SELECT sum(l.line_amount)::text FROM claim.claim_line l JOIN claim.claim_version v ON v.tenant_id=l.tenant_id AND v.id=l.version_id WHERE v.claim_id=c.id)
                FROM claim.claim c WHERE c.tenant_id=$1 AND c.source_id=$2`,
				f.tenant, booking.bookingID).Scan(&versions, &lines, &decisions, &adjustments, &total)
			if err != nil {
				t.Fatal(err)
			}
			if versions != 1 || lines != 1 || decisions != 1 || adjustments != 0 {
				t.Fatalf("duplicated fee effects: versions=%d lines=%d decisions=%d adjustments=%d", versions, lines, decisions, adjustments)
			}
			// Numeric scale belongs to PostgreSQL; compare as a numeric expression.
			var exact bool
			if err := f.h.Admin.QueryRow(ctx, "SELECT $1::numeric=800", total).Scan(&exact); err != nil || !exact {
				t.Fatalf("frozen fee changed: amount=%s err=%v", total, err)
			}
		})
	}
}
