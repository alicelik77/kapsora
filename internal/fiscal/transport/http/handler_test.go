package fiscalhttp

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/celikbros/kapsora/internal/fiscal/application"
	"github.com/celikbros/kapsora/internal/identity"
)

func TestStrictFiscalBodyAndIfMatch(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		want       bool
	}{
		{"valid", `{"invoiceId":"00000000-0000-4000-8000-000000000001","invoiceVersion":1}`, true},
		{"duplicate", `{"invoiceVersion":1,"invoiceVersion":2}`, false},
		{"unknown", `{"invoiceVersion":1,"invoiceId":"00000000-0000-4000-8000-000000000001","rawXml":"secret"}`, false},
		{"trailing", `{"invoiceVersion":1} {}`, false},
		{"null", `null`, false},
		{"array", `[]`, false},
		{"malformed", `{"invoiceVersion":`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("PUT", "/", strings.NewReader(tc.body))
			w := httptest.NewRecorder()
			var body struct {
				InvoiceID      string `json:"invoiceId"`
				InvoiceVersion int64  `json:"invoiceVersion"`
			}
			got := jsonBody(w, r, &body)
			if got != tc.want {
				t.Fatalf("accepted=%v status=%d", got, w.Code)
			}
		})
	}
	for _, tc := range []struct {
		etag   string
		status int
	}{
		{`"1"`, 200}, {`"12"`, 200}, {``, 428}, {`W/"1"`, 400}, {`1`, 400}, {`"0"`, 400}, {`"1""`, 400}, {`"01"`, 200},
	} {
		r := httptest.NewRequest("PUT", "/", nil)
		r.Header.Set("If-Match", tc.etag)
		w := httptest.NewRecorder()
		_, ok := match(w, r)
		if ok != (tc.status == 200) || !ok && w.Code != tc.status {
			t.Fatalf("etag %q: ok=%v status=%d", tc.etag, ok, w.Code)
		}
	}
}

type testDenier struct {
	permission string
	err        error
}

func (d *testDenier) Deny(w http.ResponseWriter, _ *http.Request, err error, p string) {
	d.err = err
	d.permission = p
	w.WriteHeader(403)
}
func TestFiscalErrorMappingKeepsAuthorityAndConflictGeneric(t *testing.T) {
	d := &testDenier{}
	h := &Handler{denier: d}
	for _, err := range []error{application.ErrForbidden, identity.ErrPermissionDenied} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/api/v1/fiscal/inbox", nil)
		h.fail(w, r, err, application.PermissionRead)
		if w.Code != 403 || d.permission != application.PermissionRead || !errors.Is(d.err, identity.ErrPermissionDenied) {
			t.Fatalf("authority mapping: %d %v", w.Code, d.err)
		}
	}
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{application.ErrNotFound, 404, "FISCAL_INBOX_NOT_FOUND"}, {application.ErrConflict, 409, "FISCAL_INBOX_CONFLICT"}, {application.ErrInvoice, 409, "FISCAL_INBOX_CONFLICT"}, {application.ErrVersion, 412, "ETAG_MISMATCH"},
	} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/api/v1/fiscal/inbox", nil)
		h.fail(w, r, tc.err, application.PermissionRead)
		var body struct {
			Code string `json:"code"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if w.Code != tc.status || body.Code != tc.code {
			t.Fatalf("%v => %d %s", tc.err, w.Code, body.Code)
		}
	}
}
