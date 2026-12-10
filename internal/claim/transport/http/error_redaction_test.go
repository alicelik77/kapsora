package claimhttp

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestUnexpectedClaimErrorOmitsClinicalDetail(t *testing.T) {
	const marker = "SYNTHETIC_CLAIM_DIAGNOSIS_MARKER"
	var logs strings.Builder
	h := NewHandler(nil, nil, slog.New(slog.NewJSONHandler(&logs, nil)))
	request := httptest.NewRequest(http.MethodGet, "/api/v1/claims", nil)
	response := httptest.NewRecorder()
	err := fmt.Errorf("read claim: %w", &pgconn.PgError{Code: "XX000", Detail: marker})

	h.writeError(response, request, err)
	if response.Code != http.StatusInternalServerError || !strings.Contains(response.Body.String(), `"INTERNAL_ERROR"`) {
		t.Fatalf("unexpected claim fallback: status %d body %s", response.Code, response.Body.String())
	}
	if strings.Contains(logs.String(), marker) || strings.Contains(response.Body.String(), marker) {
		t.Fatal("diagnosis escaped into claim diagnostics")
	}
	if !strings.Contains(logs.String(), `"error_type":"*fmt.wrapError"`) {
		t.Fatalf("safe error class missing: %s", logs.String())
	}
}
