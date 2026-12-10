package schedulerapp

import (
	"context"
	"testing"

	"github.com/celikbros/kapsora/internal/platform/config"
)

func TestCancelledRunDoesNotUseCallerPool(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := Run(ctx, config.Config{}, nil, nil); err != nil {
		t.Fatalf("cancelled Run: %v", err)
	}
}
