// Package crypto defines the field-value envelope and index ports used for
// sensitive identifiers (v1.2 section 16.14). In encrypted mode, columns hold
// ciphertext envelopes and HMAC blind indexes. In plaintext mode, they hold
// readable envelopes and unkeyed SHA-256 indexes; the installation mode is fixed
// at startup and must not be changed by an environment-variable flip.
//
// Implementations: localkey (development, tests, single-node pilots) and
// fieldcrypto (mode selection). Callers depend only on these interfaces.
package crypto

import (
	"context"
	"errors"

	"github.com/google/uuid"
)

// Purpose namespaces key derivation so values of different kinds can never be compared
// or decrypted with each other's keys.
type Purpose string

const (
	PurposePersonIdentifier Purpose = "person.identifier"
	PurposeOrganizationTax  Purpose = "organization.tax_number"
	PurposeBankAccount      Purpose = "billing.bank_account"
	PurposeIntegratorSecret Purpose = "fiscal.integrator_secret"
	// PurposePractitionerRegistration namespaces the professional registration number of
	// a provider practitioner (WP-I3-02). It is a separate purpose from a person
	// identifier so the same digits registered as a TCKN and as a registration number
	// never produce the same blind index.
	PurposePractitionerRegistration Purpose = "provider.practitioner_registration"
	// PurposePersonContact namespaces a member's e-mail address or telephone number
	// (WP-I5-05). It is separate from a person identifier so a number recorded as a
	// member number and the same digits recorded as a telephone number are encrypted
	// under different keys and can never be compared.
	PurposePersonContact Purpose = "party.person_contact"
	// Invitations use distinct tenant-bound keys for contact, delivery and command
	// fingerprints. A contact blind index cannot be compared to a command receipt.
	PurposeInvitationContact  Purpose = "identity.invitation_contact"
	PurposeInvitationDelivery Purpose = "identity.invitation_delivery"
	PurposeInvitationCommand  Purpose = "identity.invitation_command"
)

// BlindIndexSize is the byte length of every index (HMAC-SHA256 in encrypted
// mode, SHA-256 in plaintext mode).
const BlindIndexSize = 32

// ErrInvalidEnvelope is returned when an envelope is malformed, corrupted,
// or produced by an unknown format version.
var ErrInvalidEnvelope = errors.New("crypto: invalid envelope")

// FieldCipher envelopes one field value. Encrypted envelopes embed a key id as
// a format marker; rotation is not automatic and requires an explicit migration.
// Tenant and purpose are bound into the encrypted key derivation.
type FieldCipher interface {
	Encrypt(ctx context.Context, tenantID uuid.UUID, purpose Purpose, plaintext []byte) ([]byte, error)
	Decrypt(ctx context.Context, tenantID uuid.UUID, purpose Purpose, envelope []byte) ([]byte, error)
}

// BlindIndexer derives deterministic BlindIndexSize-byte indexes for equality search.
// Callers normalise the input first (trim, upper-case, strip separators).
//
// TenantIndex binds the index to a tenant: the same TCKN yields different indexes in
// different tenants. GlobalIndex is platform-wide and used only for the shared
// organization directory (country + tax number).
type BlindIndexer interface {
	TenantIndex(ctx context.Context, tenantID uuid.UUID, purpose Purpose, normalized string) ([]byte, error)
	GlobalIndex(ctx context.Context, purpose Purpose, normalized string) ([]byte, error)
}
