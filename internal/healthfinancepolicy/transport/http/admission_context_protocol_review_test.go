package policyhttp

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAdmissionContextReviewHTTPVersionParsing(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		valid      bool
		version    *int
	}{
		{"omitted", `{"reasonCode":"OPERATING_REQUIREMENT"}`, true, nil},
		{"one", `{"reasonCode":"OPERATING_REQUIREMENT","supportedAdmissionContextVersion":1}`, true, intPtr(1)},
		{"explicit null", `{"reasonCode":"OPERATING_REQUIREMENT","supportedAdmissionContextVersion":null}`, false, nil},
		{"float", `{"reasonCode":"OPERATING_REQUIREMENT","supportedAdmissionContextVersion":1.5}`, false, nil},
		{"string", `{"reasonCode":"OPERATING_REQUIREMENT","supportedAdmissionContextVersion":"1"}`, false, nil},
		{"unknown property", `{"reasonCode":"OPERATING_REQUIREMENT","supportedAdmissionContextVersion":1,"unsafe":true}`, false, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest("POST", "/", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			var parsed publishRequest
			ok := decode(w, req, 8192, &parsed, "reasonCode")
			if ok != tc.valid {
				t.Fatalf("accepted=%t, want %t; response=%s", ok, tc.valid, w.Body.String())
			}
			if ok && ((parsed.SupportedAdmissionContextVersion == nil) != (tc.version == nil) ||
				parsed.SupportedAdmissionContextVersion != nil && *parsed.SupportedAdmissionContextVersion != *tc.version) {
				t.Fatalf("version=%v, want %v", parsed.SupportedAdmissionContextVersion, tc.version)
			}
		})
	}
}

func intPtr(n int) *int { return &n }
