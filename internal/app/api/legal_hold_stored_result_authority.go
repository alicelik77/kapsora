package api

import (
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/google/uuid"

	documentapp "github.com/celikbros/kapsora/internal/document/application"
	"github.com/celikbros/kapsora/internal/identity"
	identityhttp "github.com/celikbros/kapsora/internal/identity/transport/http"
	"github.com/celikbros/kapsora/internal/platform/idempotency"
)

// legalHoldIdempotent protects successful place and release receipts after the
// idempotency claim's possible row-lock wait. Failed cached outcomes retain the
// platform's ordinary replay contract.
func (d routerDeps) legalHoldIdempotent(command string, sessions *identityhttp.Middleware) func(http.Handler) http.Handler {
	return idempotency.Middleware(d.pool, idempotency.Options{
		CommandCode: command, Scope: idempotencyScope, Logger: d.logger,
		BeforeStoredResponse: func(w http.ResponseWriter, r *http.Request, stored idempotency.StoredResult) bool {
			if stored.Status < 200 || stored.Status >= 300 {
				return false
			}
			return d.legalHoldReceiptGate(w, r, stored, command, sessions)
		},
	})
}

type legalHoldReceiptBody struct {
	ID            uuid.UUID  `json:"id"`
	ObjectID      *uuid.UUID `json:"documentId"`
	PersonID      *uuid.UUID `json:"personId"`
	AggregateType *string    `json:"aggregateType"`
	AggregateID   *uuid.UUID `json:"aggregateId"`
	Reason        string     `json:"reason"`
	PlacedBy      *uuid.UUID `json:"placedBy"`
	PlacedAt      time.Time  `json:"placedAt"`
	ReleasedBy    *uuid.UUID `json:"releasedBy"`
	ReleasedAt    *time.Time `json:"releasedAt"`
	RowVersion    int64      `json:"rowVersion"`
}

type legalHoldPlaceRequest struct {
	ObjectID      *uuid.UUID `json:"documentId"`
	PersonID      *uuid.UUID `json:"personId"`
	AggregateType *string    `json:"aggregateType"`
	AggregateID   *uuid.UUID `json:"aggregateId"`
	Reason        string     `json:"reason"`
}

func (d routerDeps) legalHoldReceiptGate(w http.ResponseWriter, r *http.Request,
	stored idempotency.StoredResult, command string, sessions *identityhttp.Middleware,
) bool {
	denyWith := func(err error) bool {
		if sessions != nil {
			sessions.Deny(w, r, err, documentapp.PermissionLegalHold)
		} else {
			identityhttp.WriteAuthError(w, r, err, d.logger)
		}
		return true
	}
	deny := func() bool { return denyWith(identity.ErrPermissionDenied) }
	if d.documents == nil || (command != "legal_hold.place" && command != "legal_hold.release") ||
		stored.Clinical != nil || stored.Claim != nil || stored.RequestAuthorization != nil || stored.Document != nil {
		return deny()
	}
	original, ok := identity.FromContext(r.Context())
	if !ok {
		return denyWith(identity.ErrUnauthenticated)
	}
	current, err := d.ident.currentExportContext(r.Context(), original)
	if err != nil {
		return denyWith(err)
	}
	if !documentapp.LegalHoldAllowed(current) {
		return deny()
	}
	var body legalHoldReceiptBody
	if err := json.Unmarshal(stored.Body, &body); err != nil || body.ID == uuid.Nil ||
		!validLegalHoldReceiptTargets(body.ObjectID, body.PersonID, body.AggregateType, body.AggregateID) {
		return deny()
	}
	switch command {
	case "legal_hold.place":
		if stored.Status != http.StatusCreated || body.RowVersion != 1 ||
			body.ReleasedAt != nil || body.ReleasedBy != nil {
			return deny()
		}
		requestBytes, err := io.ReadAll(r.Body)
		if err != nil {
			return deny()
		}
		var request legalHoldPlaceRequest
		if err := json.Unmarshal(requestBytes, &request); err != nil ||
			!sameLegalHoldReceiptTargets(body.ObjectID, body.PersonID, body.AggregateType, body.AggregateID,
				request.ObjectID, request.PersonID, request.AggregateType, request.AggregateID) ||
			body.Reason != request.Reason {
			return deny()
		}
	case "legal_hold.release":
		if stored.Status != http.StatusOK || body.ID != documentReceiptPathID(r, "legalHoldId") ||
			body.RowVersion != 2 || body.ReleasedAt == nil || body.ReleasedBy == nil {
			return deny()
		}
	}
	hold, err := d.documents.StoredReceiptLegalHold(r.Context(), current, body.ID)
	if err != nil || !sameLegalHoldReceiptTargets(body.ObjectID, body.PersonID, body.AggregateType, body.AggregateID,
		hold.ObjectID, hold.PersonID, hold.AggregateType, hold.AggregateID) ||
		body.Reason != hold.Reason || !sameOptionalUUID(body.PlacedBy, hold.PlacedBy) ||
		body.PlacedAt.IsZero() || !body.PlacedAt.Equal(hold.PlacedAt) {
		return deny()
	}
	if command == "legal_hold.place" &&
		(body.PlacedBy == nil || *body.PlacedBy != current.Principal.ActorID) {
		return deny()
	}
	if command == "legal_hold.release" &&
		(hold.ReleasedAt == nil || !samePersistedHoldTime(*body.ReleasedAt, *hold.ReleasedAt) ||
			!sameOptionalUUID(body.ReleasedBy, hold.ReleasedBy) ||
			*body.ReleasedBy != current.Principal.ActorID || body.RowVersion != hold.RowVersion) {
		return deny()
	}
	return false
}

// pgx encodes PostgreSQL timestamps by truncating to microseconds. The response
// retains the application clock's nanoseconds, so compare at persisted precision.
func samePersistedHoldTime(response, persisted time.Time) bool {
	return response.UTC().Truncate(time.Microsecond).Equal(persisted.UTC())
}

func validLegalHoldReceiptTargets(objectID, personID *uuid.UUID, aggregateType *string, aggregateID *uuid.UUID) bool {
	if objectID != nil && *objectID == uuid.Nil || personID != nil && *personID == uuid.Nil ||
		aggregateID != nil && *aggregateID == uuid.Nil || (aggregateType == nil) != (aggregateID == nil) ||
		aggregateType != nil && *aggregateType == "" {
		return false
	}
	return objectID != nil || personID != nil || aggregateID != nil
}

func sameLegalHoldReceiptTargets(aObject, aPerson *uuid.UUID, aType *string, aAggregate *uuid.UUID,
	bObject, bPerson *uuid.UUID, bType *string, bAggregate *uuid.UUID,
) bool {
	if !sameOptionalUUID(aObject, bObject) || !sameOptionalUUID(aPerson, bPerson) ||
		!sameOptionalUUID(aAggregate, bAggregate) || (aType == nil) != (bType == nil) {
		return false
	}
	return aType == nil || *aType == *bType
}
