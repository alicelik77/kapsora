package mock

import (
	"errors"
	"testing"
)

func TestCheckedInSyntheticCatalog(t *testing.T) {
	seen := map[string]bool{}
	for _, key := range Keys() {
		f, raw, err := Lookup(key)
		if err != nil {
			t.Fatalf("%s: %v", key, err)
		}
		if seen[f.Key] || len(raw) == 0 || f.EnvelopeID.String() == "" || f.ETTN.String() == "" {
			t.Fatalf("invalid fixture %s", key)
		}
		seen[f.Key] = true
	}
	if _, _, err := Lookup("client-supplied.xml"); !errors.Is(err, ErrUnknownFixture) {
		t.Fatalf("unknown fixture: %v", err)
	}
}
