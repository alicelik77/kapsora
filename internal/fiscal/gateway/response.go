package gateway

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ResponsePort is an internal synthetic delivery contract. The payload is a
// versioned simulator message, never a UBL ApplicationResponse or vendor code.
type ResponsePort interface {
	SendResponseTx(context.Context, pgx.Tx, ResponseRequest) (ResponseReceipt, error)
	GetResponseReceipt(context.Context, uuid.UUID, string) (ResponseReceipt, bool, error)
	ObserveAcknowledgement(context.Context, ResponseReceipt) error
}

type ResponseRequest struct {
	TenantID    uuid.UUID
	ResponseID  uuid.UUID
	DeliveryKey string
	Payload     []byte
	SHA256      [32]byte
}
type ResponseReceipt struct {
	ID            uuid.UUID
	DeliveryKey   string
	PayloadSHA256 [32]byte
	RecordedAt    time.Time
	Provenance    string
}
