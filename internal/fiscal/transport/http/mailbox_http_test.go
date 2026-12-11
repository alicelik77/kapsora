package fiscalhttp

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/fiscal/application"
	"github.com/celikbros/kapsora/internal/identity"
)

func TestMockDTOUsesCamelCaseAndExcludesTransportSecrets(t *testing.T) {
	entry := entryView(application.MailboxEntry{ID: uuid.New(), MailboxID: uuid.New(), EnvelopeID: uuid.New(), DocumentID: uuid.New(), ETTN: uuid.New(), ContinuationAfter: "private-transport-cursor"})
	run := runView(application.MailboxRun{ID: uuid.New(), MailboxID: uuid.New(), RequestKey: "private-request-key", StartingContinuation: "private-start", LeaseToken: uuid.New()})
	encoded, err := json.Marshal(struct {
		Entry entryDTO `json:"entry"`
		Run   runDTO   `json:"run"`
	}{entry, run})
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{`"mailboxId"`, `"envelopeId"`, `"documentId"`, `"xmlUuid"`, `"startingSequence"`} {
		if !strings.Contains(string(encoded), field) {
			t.Fatalf("missing camelCase %s in %s", field, encoded)
		}
	}
	for _, secret := range []string{"private-transport-cursor", "private-request-key", "private-start"} {
		if strings.Contains(string(encoded), secret) {
			t.Fatalf("transport secret serialized: %s", secret)
		}
	}
}

func TestMockRoutesDisabledOutsideDemo(t *testing.T) {
	h := NewMailboxHandler(nil, &testDenier{}, false)
	r := chi.NewRouter()
	passthrough := func(next http.Handler) http.Handler { return next }
	h.Routes(r, passthrough, passthrough, passthrough, passthrough)
	for _, path := range []string{"/fiscal/mock-mailboxes/", "/fiscal/mock-mailboxes/00000000-0000-4000-8000-000000000001", "/fiscal/mock-fixtures/invoice-1"} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 404 {
			t.Fatalf("%s: %d", path, w.Code)
		}
	}
}

func TestMockErrorMapping(t *testing.T) {
	d := &testDenier{}
	h := NewMailboxHandler(nil, d, true)
	for _, tc := range []struct {
		e    error
		code int
	}{
		{application.ErrMockMailbox, 404}, {application.ErrMockConflict, 409}, {application.ErrMockVersion, 412}, {application.ErrMockBusy, 409}, {application.ErrMockBackoff, 429}, {application.ErrInvalid, 422},
	} {
		w := httptest.NewRecorder()
		h.fail(w, httptest.NewRequest("GET", "/", nil), tc.e)
		if w.Code != tc.code {
			t.Fatalf("%v: %d", tc.e, w.Code)
		}
	}
	w := httptest.NewRecorder()
	h.fail(w, httptest.NewRequest("GET", "/", nil), application.ErrForbidden)
	if w.Code != 403 || !errors.Is(d.err, identity.ErrPermissionDenied) {
		t.Fatalf("grant denial: %d %v", w.Code, d.err)
	}
}
