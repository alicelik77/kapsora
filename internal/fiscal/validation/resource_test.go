package validation

import (
	"context"
	"strings"
	"testing"
)

// Exercise both admitted slots with near-cap inputs, rather than measuring
// concurrent resource use from the much smaller official example alone.
func TestTwoNearMaximumChecks(t *testing.T) {
	v, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	child := "<n4:b>" + strings.Repeat("x", 200) + "</n4:b>"
	raw := reviewExtension(t, []byte("<n4:a>"+strings.Repeat(child, 9000)+"</n4:a>"))
	start := make(chan struct{})
	results := make(chan Result, 2)
	for range 2 {
		go func() {
			<-start
			results <- v.Validate(context.Background(), raw)
		}()
	}
	close(start)
	for range 2 {
		if r := <-results; r.XSD != Pass {
			t.Fatalf("admitted near-cap check: %s", r.XSD)
		}
	}
}
