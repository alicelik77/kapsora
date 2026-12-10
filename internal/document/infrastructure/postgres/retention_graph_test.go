package documentpg

import (
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestHeldReferenceViolationMatchesOnlyNamedConstraint(t *testing.T) {
	for _, tc := range []struct {
		code, constraint string
		want             bool
	}{
		{"23514", "document_held_reference", true},
		{"23514", "document_reference_unavailable", false},
		{"23514", "unrelated_check", false},
		{"23505", "document_held_reference", false},
	} {
		got := heldReferenceViolation(&pgconn.PgError{Code: tc.code, ConstraintName: tc.constraint})
		if got != tc.want {
			t.Fatalf("code=%s constraint=%s: got %t, want %t", tc.code, tc.constraint, got, tc.want)
		}
	}
}
