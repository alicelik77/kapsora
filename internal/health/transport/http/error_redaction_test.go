package healthhttp

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestUnexpectedHealthErrorOmitsClinicalDetail(t *testing.T) {
	const marker = "SYNTHETIC_CLINICAL_NOTE_MARKER"
	var logs strings.Builder
	h := NewHandler(nil, nil, slog.New(slog.NewJSONHandler(&logs, nil)))
	request := httptest.NewRequest(http.MethodGet, "/api/v1/health-cases", nil)
	response := httptest.NewRecorder()
	err := fmt.Errorf("read case: %w", &pgconn.PgError{Code: "XX000", Detail: marker})

	h.writeError(response, request, err)
	if response.Code != http.StatusInternalServerError || !strings.Contains(response.Body.String(), `"INTERNAL_ERROR"`) {
		t.Fatalf("unexpected health fallback: status %d body %s", response.Code, response.Body.String())
	}
	if strings.Contains(logs.String(), marker) || strings.Contains(response.Body.String(), marker) {
		t.Fatal("clinical note escaped into health diagnostics")
	}
	if !strings.Contains(logs.String(), `"error_type":"*fmt.wrapError"`) {
		t.Fatalf("safe error class missing: %s", logs.String())
	}
}
