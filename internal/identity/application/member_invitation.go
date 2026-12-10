package application

import (
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

var (
	ErrMemberInvitationConflict = errors.New("identity: member invitation conflict")
	ErrMemberInvitationInvalid  = errors.New("identity: invalid member invitation")
	ErrMemberRoleInvalid        = errors.New("identity: member role invalid")
)

type MemberVerification struct {
	Method    string `json:"method"`
	Reference string `json:"reference"`
	Confirmed bool   `json:"confirmed"`
}

func (v MemberVerification) Valid() bool {
	switch v.Method {
	case "IN_PERSON", "KNOWN_CHANNEL", "INSTITUTION_PROCESS":
	default:
		return false
	}
	ref := strings.TrimSpace(v.Reference)
	return v.Confirmed && len(ref) >= 3 && len(ref) <= 120 && !strings.ContainsAny(ref, "\r\n\x00")
}

type MemberInvitationCreate struct {
	PersonID              uuid.UUID          `json:"personId"`
	ExpectedPersonVersion *int64             `json:"expectedPersonVersion,omitempty"`
	RecipientEmail        string             `json:"recipientEmail"`
	DeliveryChannel       string             `json:"deliveryChannel"`
	Verification          MemberVerification `json:"verification"`
}

type MemberInvitationSummary struct {
	InvitationID      uuid.UUID                `json:"invitationId"`
	PersonID          uuid.UUID                `json:"personId"`
	PersonDisplayName string                   `json:"personDisplayName"`
	MaskedRecipient   string                   `json:"maskedRecipient"`
	RecipientEmail    string                   `json:"recipientEmail,omitempty"`
	Status            string                   `json:"status"`
	DeliveryChannel   string                   `json:"deliveryChannel"`
	DeliveryStatus    string                   `json:"deliveryStatus"`
	CreatedAt         time.Time                `json:"createdAt"`
	ExpiresAt         time.Time                `json:"expiresAt"`
	RowVersion        int64                    `json:"rowVersion"`
	Actions           *MemberInvitationActions `json:"actions,omitempty"`
}

type MemberInvitationActions struct {
	Approve bool `json:"approve"`
	Handoff bool `json:"handoff"`
	Cancel  bool `json:"cancel"`
}

type MemberInvitationPerson struct {
	PersonID    uuid.UUID `json:"personId"`
	DisplayName string    `json:"displayName"`
	RowVersion  int64     `json:"rowVersion"`
}

type MemberInvitationOptions struct {
	ManualEnabled bool                     `json:"manualEnabled"`
	EmailEnabled  bool                     `json:"emailEnabled"`
	Persons       []MemberInvitationPerson `json:"persons"`
}

type InvitationHandoff struct {
	Code            string    `json:"code"`
	ExpiresAt       time.Time `json:"expiresAt"`
	RowVersion      int64     `json:"rowVersion"`
	DeliveryChannel string    `json:"deliveryChannel"`
	DeliveryStatus  string    `json:"deliveryStatus"`
}
