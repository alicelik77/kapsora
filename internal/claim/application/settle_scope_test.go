package application

import (
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/claim/domain"
)

// TestOnlyOutpatientHealthClaimsSettleOnDecision pins the scope of decision-time settlement:
// an inpatient stay, a lodging claim and a reimbursement keep their own consumption paths and
// are never settled here, and neither is a claim that names no authorization.
func TestOnlyOutpatientHealthClaimsSettleOnDecision(t *testing.T) {
	authorization := uuid.New()
	text := func(v string) *string { return &v }
	cases := []struct {
		name   string
		record ClaimRecord
		want   bool
	}{
		{"manual outpatient", ClaimRecord{DomainCode: domain.DomainHealth, AuthorizationID: &authorization}, true},
		{"case outpatient", ClaimRecord{DomainCode: domain.DomainHealth, AuthorizationID: &authorization,
			SourceType: text(domain.SourceHealthCase)}, true},
		{"no authorization", ClaimRecord{DomainCode: domain.DomainHealth}, false},
		{"inpatient stay", ClaimRecord{DomainCode: domain.DomainHealth, AuthorizationID: &authorization,
			SourceType: text(inpatientStaySource)}, false},
		{"lodging booking", ClaimRecord{DomainCode: "ACCOMMODATION", AuthorizationID: &authorization,
			SourceType: text(domain.SourceBooking)}, false},
		{"booking in health", ClaimRecord{DomainCode: domain.DomainHealth, AuthorizationID: &authorization,
			SourceType: text(domain.SourceBooking)}, false},
		{"reimbursement", ClaimRecord{DomainCode: domain.DomainHealth, AuthorizationID: &authorization,
			SourceType: text(domain.SourceReimbursement)}, false},
	}
	for _, c := range cases {
		if got := settlesOnDecision(c.record); got != c.want {
			t.Errorf("%s: settlesOnDecision = %v, want %v", c.name, got, c.want)
		}
	}
}
