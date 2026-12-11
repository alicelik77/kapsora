package postgres

import (
	"errors"
	"testing"

	"github.com/celikbros/kapsora/internal/healthfinancepolicy/application"
)

func TestMonthlyProofInt32Boundaries(t *testing.T) {
	for _, value := range []int{0, 5000} {
		got, err := monthlyProofInt32(value)
		if err != nil || got != int32(value) {
			t.Fatalf("value %d: got %d, %v", value, got, err)
		}
	}
	for _, value := range []int{-1, 5001} {
		if _, err := monthlyProofInt32(value); !errors.Is(err, application.ErrMonthlyCountConfiguration) {
			t.Fatalf("value %d: expected configuration error, got %v", value, err)
		}
	}
}
