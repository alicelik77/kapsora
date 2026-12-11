// Package gateway names the deliberately narrow local inbox retrieval port.
// Outbound issue, taxpayer lookup, response sending, and vendor status mapping
// remain unimplemented capabilities of the broader fiscal plan.
package gateway

import (
	"context"
	"time"

	"github.com/google/uuid"
)

type FetchRequest struct {
	TenantID, MailboxID uuid.UUID
	FixtureSet          string
	FixtureVersion      int
	Continuation        string
	PageSize            int
}
type Envelope struct {
	EntryID, EnvelopeID, DocumentID, ETTN uuid.UUID
	Sequence                              int
	SHA256                                string
	SyntheticReceivedAt                   time.Time
	AdapterKind                           string
	ContinuationAfter                     string
}
type FetchResult struct {
	Envelopes        []Envelope
	NextContinuation string
}
type StatusRequest struct{ TenantID, MailboxID, EnvelopeID uuid.UUID }
type Status struct {
	EnvelopeID uuid.UUID
	Outcome    string
	ObservedAt *time.Time
}
type Port interface {
	FetchInbox(context.Context, FetchRequest) (FetchResult, error)
	GetStatus(context.Context, StatusRequest) (Status, error)
}
