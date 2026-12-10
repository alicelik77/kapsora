package idempotency

import (
	"io"
	"net/http"
	"testing"

	"github.com/google/uuid"
)

func TestInvoiceDocumentReceiptGetBodySurvivesResourceGate(t *testing.T) {
	const request = `{"providerOrganizationId":"0192a000-0000-7000-8000-000000000001","documentId":null}`
	var checked bool
	f := newFixture(t, Options{
		BeforeStoredResult: func(_ http.ResponseWriter, r *http.Request) bool {
			if _, err := io.ReadAll(r.Body); err != nil {
				t.Fatalf("resource gate read: %v", err)
			}
			return false
		},
		BeforeStoredResponse: func(_ http.ResponseWriter, r *http.Request, stored StoredResult) bool {
			if stored.ResourceType != "things" || stored.ResourceID != uuid.MustParse("0192a000-0000-7000-8000-000000000001") {
				t.Fatalf("persisted resource witness = %s/%s", stored.ResourceType, stored.ResourceID)
			}
			if r.GetBody == nil {
				t.Fatal("saved request accessor missing")
			}
			body, err := r.GetBody()
			if err != nil {
				t.Fatalf("saved request accessor: %v", err)
			}
			defer func() { _ = body.Close() }()
			got, err := io.ReadAll(body)
			if err != nil || string(got) != request {
				t.Fatalf("saved request body = %q, %v", got, err)
			}
			checked = true
			return false
		},
	}, createdHandler)
	if first := f.do(http.MethodPost, request, sampleIdempotencyKey); first.Code != http.StatusCreated {
		t.Fatalf("first status = %d", first.Code)
	}
	if replay := f.do(http.MethodPost, request, sampleIdempotencyKey); replay.Code != http.StatusCreated {
		t.Fatalf("replay status = %d", replay.Code)
	}
	if !checked || f.calls.Load() != 1 {
		t.Fatalf("source proof checked=%t, command calls=%d", checked, f.calls.Load())
	}
}
