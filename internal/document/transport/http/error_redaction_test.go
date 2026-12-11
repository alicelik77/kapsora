package documenthttp

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/celikbros/kapsora/internal/document/application"
)

func TestDocumentErrorsOmitPrivateDetails(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		status int
		code   string
		marker string
	}{
		{
			name: "unexpected database detail", status: http.StatusInternalServerError,
			code: "INTERNAL_ERROR", marker: "SYNTHETIC_DOCUMENT_FILENAME_MARKER",
			err: fmt.Errorf("read document: %w", &pgconn.PgError{Code: "XX000", Detail: "SYNTHETIC_DOCUMENT_FILENAME_MARKER"}),
		},
		{
			name: "retryable storage bearer URL", status: http.StatusServiceUnavailable,
			code: "DOCUMENT_STORE_UNAVAILABLE", marker: "SYNTHETIC_SIGNED_URL_TOKEN_MARKER",
			err: fmt.Errorf("presign https://store.example/file?token=SYNTHETIC_SIGNED_URL_TOKEN_MARKER: %w", application.ErrStoreUnavailable),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var logs strings.Builder
			h := NewHandler(nil, nil, slog.New(slog.NewJSONHandler(&logs, nil)))
			request := httptest.NewRequest(http.MethodGet, "/api/v1/documents", nil)
			response := httptest.NewRecorder()

			h.writeError(response, request, tc.err)
			if response.Code != tc.status || !strings.Contains(response.Body.String(), `"`+tc.code+`"`) {
				t.Fatalf("document status/code = %d %s", response.Code, response.Body.String())
			}
			if strings.Contains(logs.String(), tc.marker) || strings.Contains(response.Body.String(), tc.marker) {
				t.Fatal("private document detail escaped into diagnostics")
			}
			if !strings.Contains(logs.String(), `"error_type":"*fmt.wrapError"`) {
				t.Fatalf("safe error class missing: %s", logs.String())
			}
		})
	}
}

func TestHeldDocumentLinkReturnsConflict(t *testing.T) {
	h := NewHandler(nil, nil, slog.New(slog.NewTextHandler(&strings.Builder{}, nil)))
	response := httptest.NewRecorder()
	h.writeError(response, httptest.NewRequest(http.MethodDelete, "/api/v1/documents/links", nil),
		application.ErrLegalHold)
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), `"DOCUMENT_LEGAL_HOLD"`) {
		t.Fatalf("held link status/code = %d %s", response.Code, response.Body.String())
	}
}
