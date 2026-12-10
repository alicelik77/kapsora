package fiscalhttp

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/platform/httpx"
)

func TestSyntheticMatchCursorCannotCrossAuthorityOrFilter(t *testing.T) {
	codec, err := httpx.NewCursorCodec([]byte("synthetic-match-test-cursor-secret"))
	if err != nil {
		t.Fatal(err)
	}
	h := &SyntheticMatchHandler{cursors: codec}
	want := syntheticMatchCursor{Kind: "synthetic-match-traces-v1", Tenant: uuid.New(), Actor: uuid.New(), Scope: uuid.New(), Filter: "AMBIGUOUS", Limit: 25, AfterSequence: -1}
	position := want
	position.AfterSequence = 0
	raw := h.encodeCursor(position)
	got, err := h.cursor(raw, want)
	if err != nil || got.AfterSequence != 0 {
		t.Fatalf("first sequence lost: %+v %v", got, err)
	}
	for _, tc := range []struct {
		name   string
		change func(*syntheticMatchCursor)
	}{
		{"other tenant", func(v *syntheticMatchCursor) { v.Tenant = uuid.New() }},
		{"other actor", func(v *syntheticMatchCursor) { v.Actor = uuid.New() }},
		{"other run", func(v *syntheticMatchCursor) { v.Scope = uuid.New() }},
		{"other filter", func(v *syntheticMatchCursor) { v.Filter = "SYNTHETIC_MATCHED" }},
		{"other page size", func(v *syntheticMatchCursor) { v.Limit = 100 }},
		{"other resource", func(v *syntheticMatchCursor) { v.Kind = "synthetic-match-list-v1" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			changed := want
			tc.change(&changed)
			if _, err := h.cursor(raw, changed); err == nil {
				t.Fatal("foreign cursor accepted")
			}
		})
	}
	if _, err := h.cursor(raw+"x", want); err == nil {
		t.Fatal("modified cursor accepted")
	}
	position.ExpiresAt = time.Now().Add(-time.Second).Unix()
	b, _ := json.Marshal(position)
	if _, err := h.cursor(codec.EncodeBound(b), want); err == nil {
		t.Fatal("expired cursor accepted")
	}
	position.ExpiresAt = time.Now().Add(time.Hour).Unix()
	position.AfterSequence = 1000
	b, _ = json.Marshal(position)
	if _, err := h.cursor(codec.EncodeBound(b), want); err == nil {
		t.Fatal("out-of-corpus cursor accepted")
	}
}
