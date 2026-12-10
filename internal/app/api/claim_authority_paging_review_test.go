package api

import (
	"net/http"
	"net/url"
	"testing"
)

func TestClaimAuthorityFiltersBeforeEveryKeysetPage(t *testing.T) {
	f := newClaimAuthorityFixture(t)
	p := f.p
	p.scopedConsumerActor("claimpageseed", f.a, f.b, "claim.create", "claim.read")
	expected := map[string]bool{}
	expected[f.create("claimpageseed", f.a, "PAGE_A1")] = true
	f.create("claimpageseed", f.b, "PAGE_B1")
	expected[f.create("claimpageseed", f.a, "PAGE_A2")] = true
	f.create("claimpageseed", f.b, "PAGE_B2")
	_, role := p.scopedConsumerActor("claimpageactor", f.a, f.b, "claim.read")
	p.h.AdminExec(`DELETE FROM iam.access_grant WHERE tenant_id=$1 AND role_id=$2 AND scope_id=$3`, p.tenant, role, f.b)
	clinicalReviewGrant(p, "claimpageactor", "CLAIM_PAGE_CREATE_B", "claim.create", f.b)
	walk := func(actor string, want int) {
		t.Helper()
		cursor := ""
		seen := map[string]bool{}
		for page := 0; page < 6; page++ {
			status, body, _ := p.request(actor, http.MethodGet, "/api/v1/claims/?limit=1&cursor="+url.QueryEscape(cursor), nil, map[string]string{"X-Kapsora-App": "provider"})
			if status != http.StatusOK {
				t.Fatalf("page %d: %d %v", page, status, body)
			}
			items := body["items"].([]any)
			if len(items) != 1 {
				t.Fatalf("page %d size %d, expected one authorized row", page, len(items))
			}
			id := items[0].(map[string]any)["id"].(string)
			if seen[id] || (actor == "claimpageactor" && !expected[id]) {
				t.Fatalf("duplicate or unauthorized row on page %d: %s", page, id)
			}
			seen[id] = true
			next, _ := body["nextCursor"].(string)
			if next == "" {
				if len(seen) != want {
					t.Fatalf("authorized rows=%d want=%d", len(seen), want)
				}
				return
			}
			if next == cursor {
				t.Fatal("cursor did not advance")
			}
			cursor = next
		}
		t.Fatal("pagination did not terminate")
	}
	walk("claimpageactor", 2)
	// Multiple organizations on the same read permission legitimately see both.
	walk("claimpageseed", 4)
}
