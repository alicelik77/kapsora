package partyhttp

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestUnexpectedImportDriverErrorDoesNotLogIdentifier(t *testing.T) {
	const identifier = "PRIVATE_IMPORT_IDENTIFIER_MARKER"
	var logs strings.Builder
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	h := NewImportHandler(nil, nil, logger)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/imports/members", nil)
	response := httptest.NewRecorder()
	err := fmt.Errorf("stage import: %w", &pgconn.PgError{
		Code:   "23505",
		Detail: "Key (source_record_id)=(" + identifier + ") already exists",
	})

	h.writeImportError(response, request, err)
	if response.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", response.Code)
	}
	if strings.Contains(logs.String(), identifier) || strings.Contains(response.Body.String(), identifier) {
		t.Fatal("submitted identifier leaked through unexpected import error")
	}
	if !strings.Contains(logs.String(), `"error_type":"*fmt.wrapError"`) {
		t.Fatalf("safe diagnostic type missing: %s", logs.String())
	}
}
