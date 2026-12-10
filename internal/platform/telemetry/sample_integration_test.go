package telemetry

import (
	"context"
	"testing"

	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

// The disposable DB proves the app role sees scan backlog only when the sampler
// binds tenant RLS, while outbox state remains global to the worker.
func TestSampleDBQueueAggregatesThroughAppRole(t *testing.T) {
	h := dbtest.New(t)
	tenant := h.CreateTenant("TELTEST")
	h.AdminExec(`INSERT INTO document.object
		(tenant_id,object_key,original_filename,content_type,scan_status)
		VALUES ($1,'telemetry/test','sample.txt','text/plain','SCANNING')`, tenant)
	h.AdminExec(`INSERT INTO system.outbox_event
		(tenant_id,aggregate_type,aggregate_id,event_type,payload_json,status,attempt_count,occurred_at)
		VALUES ($1,'TEST',uuidv7(),'telemetry.test','{}','FAILED',2,clock_timestamp()-interval '10 seconds')`, tenant)
	r := SampleDB(context.Background(), h.App)
	if !r.Outbox.Available || r.Outbox.Pending != 1 || r.Outbox.Retried != 1 ||
		!r.Outbox.OldestAgeAvailable || !r.Outbox.DeadLettersAvailable || r.Outbox.DeadLetters != 0 {
		t.Fatalf("outbox aggregate unavailable or wrong: %+v", r.Outbox)
	}
	if !r.Scan.Available || r.Scan.Pending != 1 {
		t.Fatalf("RLS-bound scan backlog unavailable or wrong: %+v", r.Scan)
	}
}
