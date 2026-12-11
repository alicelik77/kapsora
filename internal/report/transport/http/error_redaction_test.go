package reporthttp

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestUnexpectedReportErrorOmitsDriverDetail(t *testing.T) {
	const marker = "SYNTHETIC_REPORT_EXPORT_ROW_MARKER"
	var logs strings.Builder
	h := NewHandler(nil, nil, slog.New(slog.NewJSONHandler(&logs, nil)))
	request := httptest.NewRequest(http.MethodGet, "/api/v1/exports", nil)
	response := httptest.NewRecorder()
	err := fmt.Errorf("list exports: %w", &pgconn.PgError{Code: "XX000", Message: marker, Detail: marker})
	if !strings.Contains(err.Error(), marker) {
		t.Fatal("synthetic driver error would not reach the prior raw-error log")
	}

	h.writeError(response, request, err)
	if response.Code != http.StatusInternalServerError || !strings.Contains(response.Body.String(), `"INTERNAL_ERROR"`) {
		t.Fatalf("unexpected report fallback: status %d body %s", response.Code, response.Body.String())
	}
	if strings.Contains(logs.String(), marker) || strings.Contains(response.Body.String(), marker) {
		t.Fatal("export row detail escaped into report diagnostics")
	}
	if !strings.Contains(logs.String(), `"error_type":"*fmt.wrapError"`) ||
		!strings.Contains(logs.String(), `"operation":"report.http.request"`) {
		t.Fatalf("bounded diagnostic fields missing: %s", logs.String())
	}
}
