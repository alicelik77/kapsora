package notificationhttp

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestUnexpectedNotificationErrorDoesNotLogPrivateDetail(t *testing.T) {
	const marker = "PRIVATE_NOTIFICATION_IDENTIFIER_MARKER"
	var logs strings.Builder
	h := NewHandler(nil, nil, slog.New(slog.NewJSONHandler(&logs, nil)))
	request := httptest.NewRequest(http.MethodPost, "/api/v1/notification-messages", nil)
	response := httptest.NewRecorder()
	err := fmt.Errorf("store notification: %w", &pgconn.PgError{
		Code: "23505", Detail: "Key (recipient)=(" + marker + ") already exists",
	})

	h.writeError(response, request, err)
	if response.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", response.Code)
	}
	if strings.Contains(logs.String(), marker) || strings.Contains(response.Body.String(), marker) {
		t.Fatal("notification identifier leaked through unexpected error")
	}
	if !strings.Contains(logs.String(), `"error_type":"*fmt.wrapError"`) {
		t.Fatalf("safe error class missing: %s", logs.String())
	}
}
