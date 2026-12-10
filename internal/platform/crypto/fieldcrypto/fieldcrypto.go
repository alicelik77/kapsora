// Package fieldcrypto selects encrypted or readable field storage for an
// installation. Changing mode on a populated database requires a separate data
// migration because indexes from the two modes are incompatible.
package fieldcrypto

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/platform/crypto"
	"github.com/celikbros/kapsora/internal/platform/crypto/localkey"
)

const (
	EnabledEnv    = "KAPSORA_FIELD_ENCRYPTION_ENABLED"
	ModeEncrypted = "encrypted"
	ModePlaintext = "plaintext"
)

var (
	// ErrModeMismatch reports an envelope written by the other field mode.
	ErrModeMismatch = errors.New("fieldcrypto: envelope mode mismatch")
	plaintextHeader = []byte("KAPSORA-PLAIN-V1") // 16 bytes, visibly not ciphertext
)

// Provider supplies field envelopes and indexes together, so callers cannot
// accidentally mix implementations within an installation.
type Provider interface {
	crypto.FieldCipher
	crypto.BlindIndexer
	Mode() string
}

type encrypted struct{ *localkey.Provider }

func (*encrypted) Mode() string { return ModeEncrypted }

type plaintext struct{}

func (*plaintext) Mode() string { return ModePlaintext }

// NewFromEnv defaults to encrypted mode. The enabled variable accepts only
// "true" or "false" (after trimming surrounding whitespace).
func NewFromEnv() (Provider, error) {
	value := strings.TrimSpace(os.Getenv(EnabledEnv))
	switch value {
	case "", "true":
		return New(true, os.Getenv(localkey.MasterKeyEnv))
	case "false":
		return New(false, "")
	default:
		return nil, fmt.Errorf("fieldcrypto: %s must be true or false", EnabledEnv)
	}
}

// New uses localkey's existing wire format and keyed indexes when enabled.
// The master-key argument is deliberately ignored in plaintext mode; no key
// is needed or validated in that mode.
func New(enabled bool, masterKeyHex string) (Provider, error) {
	if !enabled {
		return &plaintext{}, nil
	}
	masterKeyHex = strings.TrimSpace(masterKeyHex)
	if masterKeyHex == "" {
		return nil, fmt.Errorf("fieldcrypto: %s is required in encrypted mode", localkey.MasterKeyEnv)
	}
	key, err := hex.DecodeString(masterKeyHex)
	if err != nil {
		return nil, fmt.Errorf("fieldcrypto: %s must be 64 hexadecimal characters", localkey.MasterKeyEnv)
	}
	p, err := localkey.New(key)
	if err != nil {
		return nil, fmt.Errorf("fieldcrypto: %s must be 64 hexadecimal characters", localkey.MasterKeyEnv)
	}
	return &encrypted{p}, nil
}

func (p *encrypted) Decrypt(ctx context.Context, tenantID uuid.UUID, purpose crypto.Purpose, envelope []byte) ([]byte, error) {
	if bytes.HasPrefix(envelope, plaintextHeader) {
		return nil, ErrModeMismatch
	}
	return p.Provider.Decrypt(ctx, tenantID, purpose, envelope)
}

// Plaintext envelope: 16-byte marker | 32-byte unkeyed binding checksum |
// raw bytes. The checksum catches accidental corruption or wrong ownership;
// it is not authentication and does not hide or protect the value.
func (*plaintext) Encrypt(_ context.Context, tenantID uuid.UUID, purpose crypto.Purpose, value []byte) ([]byte, error) {
	checksum := plaintextChecksum(tenantID, purpose, value)
	out := make([]byte, 0, len(plaintextHeader)+sha256.Size+len(value))
	out = append(out, plaintextHeader...)
	out = append(out, checksum[:]...)
	return append(out, value...), nil
}

func (*plaintext) Decrypt(_ context.Context, tenantID uuid.UUID, purpose crypto.Purpose, envelope []byte) ([]byte, error) {
	if len(envelope) >= 2 && envelope[0] == 1 && envelope[1] == 1 {
		return nil, ErrModeMismatch
	}
	if len(envelope) < len(plaintextHeader)+sha256.Size || !bytes.Equal(envelope[:len(plaintextHeader)], plaintextHeader) {
		return nil, crypto.ErrInvalidEnvelope
	}
	value := envelope[len(plaintextHeader)+sha256.Size:]
	checksum := plaintextChecksum(tenantID, purpose, value)
	if !bytes.Equal(envelope[len(plaintextHeader):len(plaintextHeader)+sha256.Size], checksum[:]) {
		return nil, crypto.ErrInvalidEnvelope
	}
	return append([]byte(nil), value...), nil
}

func (*plaintext) TenantIndex(_ context.Context, tenantID uuid.UUID, purpose crypto.Purpose, normalized string) ([]byte, error) {
	if tenantID == uuid.Nil {
		return nil, errors.New("fieldcrypto: tenant index requires a tenant id")
	}
	return plaintextIndex("tenant", tenantID, purpose, normalized)
}

func (*plaintext) GlobalIndex(_ context.Context, purpose crypto.Purpose, normalized string) ([]byte, error) {
	return plaintextIndex("global", uuid.Nil, purpose, normalized)
}

func plaintextIndex(scope string, tenantID uuid.UUID, purpose crypto.Purpose, normalized string) ([]byte, error) {
	if normalized == "" {
		return nil, errors.New("fieldcrypto: empty value cannot be indexed")
	}
	h := sha256.New()
	writePart(h, []byte("kapsora-plaintext-index-v1"))
	writePart(h, []byte(scope))
	writePart(h, tenantID[:])
	writePart(h, []byte(purpose))
	writePart(h, []byte(normalized))
	return h.Sum(nil), nil
}

func plaintextChecksum(tenantID uuid.UUID, purpose crypto.Purpose, value []byte) [sha256.Size]byte {
	h := sha256.New()
	writePart(h, []byte("kapsora-plaintext-envelope-v1"))
	writePart(h, tenantID[:])
	writePart(h, []byte(purpose))
	writePart(h, value)
	var sum [sha256.Size]byte
	copy(sum[:], h.Sum(nil))
	return sum
}

func writePart(h interface{ Write([]byte) (int, error) }, value []byte) {
	var length [8]byte
	binary.BigEndian.PutUint64(length[:], uint64(len(value)))
	_, _ = h.Write(length[:])
	_, _ = h.Write(value)
}
