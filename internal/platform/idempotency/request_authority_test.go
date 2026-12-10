package idempotency

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestRequestAuthorityPersistsKnownNilProviderAndCopiedOwnership(t *testing.T) {
	for _, withProvider := range []bool{false, true} {
		name := "nil_provider"
		if withProvider {
			name = "provider"
		}
		t.Run(name, func(t *testing.T) {
			requestID, personID, providerID := uuid.New(), uuid.New(), uuid.New()
			gateCalls := 0
			f := newFixture(t, Options{BeforeStoredResponse: func(_ http.ResponseWriter, _ *http.Request, stored StoredResult) bool {
				gateCalls++
				meta := stored.RequestAuthorization
				if meta == nil || meta.Version != 1 || meta.Command != "service_request.create" || meta.Kind != "REQUEST" || meta.ResourceID != requestID || meta.SourceRequestID != requestID || meta.PersonID != personID || !meta.ProviderKnown || stored.Claim != nil || stored.Clinical != nil {
					t.Fatalf("request ownership did not survive storage: %+v", meta)
				}
				if withProvider {
					if meta.ProviderOrganizationID == nil || *meta.ProviderOrganizationID != providerID {
						t.Fatal("provider ownership changed after recording")
					}
					*meta.ProviderOrganizationID = uuid.New()
				} else if meta.ProviderOrganizationID != nil {
					t.Fatal("known nil provider changed")
				}
				meta.Command = "changed_by_gate"
				return false
			}}, func(w http.ResponseWriter, r *http.Request) {
				meta := RequestAuthorizationAuthority{Version: 99, Command: "service_request.create", Kind: "REQUEST", ResourceID: requestID, SourceRequestID: requestID, PersonID: personID, ProviderKnown: true}
				providerCopy := providerID
				if withProvider {
					meta.ProviderOrganizationID = &providerCopy
				}
				RecordRequestAuthorizationAuthority(r.Context(), meta)
				providerCopy = uuid.New()
				meta.Kind = "changed_after_recording"
				w.Header().Set("ETag", `"3"`)
				w.WriteHeader(http.StatusCreated)
				_, _ = w.Write([]byte(`{"id":"` + requestID.String() + `"}`))
			})
			first := f.do(http.MethodPost, `{}`, sampleIdempotencyKey)
			if first.Code != http.StatusCreated || strings.Contains(first.Body.String(), "requestAuthorization") {
				t.Fatal("first response changed or exposed private metadata")
			}
			for i := 0; i < 2; i++ {
				replay := f.do(http.MethodPost, `{}`, sampleIdempotencyKey)
				if replay.Code != first.Code || replay.Body.String() != first.Body.String() || replay.Header().Get("ETag") != first.Header().Get("ETag") || replay.Header().Get(ReplayedHeader) != "true" {
					t.Fatal("stored response changed on replay")
				}
			}
			if gateCalls != 2 || f.calls.Load() != 1 {
				t.Fatal("stored authority was not checked without repeating the command")
			}
		})
	}
}
