package worker

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/celikbros/kapsora/internal/notification/application"
	"github.com/celikbros/kapsora/internal/notification/infrastructure/channel"
	"github.com/celikbros/kapsora/internal/platform/config"
	"github.com/celikbros/kapsora/internal/platform/mail"
)

func TestCancelledRunDoesNotUseCallerPool(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := Run(ctx, config.Config{}, nil, nil, Options{}); err != nil {
		t.Fatalf("cancelled Run: %v", err)
	}
}

func TestDisabledSMTPLeavesEmailUndelivered(t *testing.T) {
	sender := disabledSMTP{}
	if _, err := sender.Send(context.Background(), mail.Message{To: "user@example.test"}); !errors.Is(err, mail.ErrUnavailable) {
		t.Fatalf("send error = %v, want unavailable", err)
	}
	if err := sender.Ping(context.Background()); !errors.Is(err, mail.ErrUnavailable) {
		t.Fatalf("ping error = %v, want unavailable", err)
	}
	email, err := channel.NewEmail(sender)
	if err != nil {
		t.Fatal(err)
	}
	body := "hello"
	result, err := email.Send(context.Background(), "user@example.test", application.MessageRecord{BodyRendered: &body})
	if !errors.Is(err, mail.ErrUnavailable) {
		t.Fatalf("channel error = %v, want unavailable", err)
	}
	if result.Outcome != "" {
		t.Fatalf("unexpected delivered outcome: %q", result.Outcome)
	}
}

func TestRunRejectsMissingPool(t *testing.T) {
	err := Run(context.Background(), config.Config{}, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), Options{})
	if err == nil {
		t.Fatal("expected missing pool error")
	}
}
