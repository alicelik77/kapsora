package fieldcrypto

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/platform/crypto"
	"github.com/celikbros/kapsora/internal/platform/crypto/localkey"
)

const testKey = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"

func TestEncryptedDefaultUsesLocalkeyFormatAndIndexes(t *testing.T) {
	t.Setenv(EnabledEnv, "")
	t.Setenv(localkey.MasterKeyEnv, testKey)
	p, err := NewFromEnv()
	if err != nil || p.Mode() != ModeEncrypted {
		t.Fatalf("default provider: mode=%v err=%v", modeOf(p), err)
	}
	key, _ := hex.DecodeString(testKey)
	old, err := localkey.New(key)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	tenant := uuid.New()
	purpose := crypto.PurposePersonIdentifier
	value := []byte("12345678901")
	envelope, err := p.Encrypt(ctx, tenant, purpose, value)
	if err != nil {
		t.Fatal(err)
	}
	if len(envelope) < 2 || envelope[0] != 1 || envelope[1] != 1 || bytes.Contains(envelope, value) {
		t.Fatalf("not localkey encrypted wire format: %x", envelope[:min(len(envelope), 2)])
	}
	got, err := old.Decrypt(ctx, tenant, purpose, envelope)
	if err != nil || !bytes.Equal(got, value) {
		t.Fatalf("old provider could not read: %q, %v", got, err)
	}
	oldEnvelope, err := old.Encrypt(ctx, tenant, purpose, value)
	if err != nil {
		t.Fatal(err)
	}
	got, err = p.Decrypt(ctx, tenant, purpose, oldEnvelope)
	if err != nil || !bytes.Equal(got, value) {
		t.Fatalf("new provider could not read old envelope: %q, %v", got, err)
	}
	for _, global := range []bool{false, true} {
		var a, b []byte
		if global {
			a, err = p.GlobalIndex(ctx, purpose, string(value))
			b, _ = old.GlobalIndex(ctx, purpose, string(value))
		} else {
			a, err = p.TenantIndex(ctx, tenant, purpose, string(value))
			b, _ = old.TenantIndex(ctx, tenant, purpose, string(value))
		}
		if err != nil || !bytes.Equal(a, b) {
			t.Fatalf("localkey index changed (global=%v): %x != %x, %v", global, a, b, err)
		}
	}
}

func TestPlaintextWithoutMasterAndScopeBinding(t *testing.T) {
	t.Setenv(EnabledEnv, "false")
	t.Setenv(localkey.MasterKeyEnv, "invalid-unused-value")
	p, err := NewFromEnv()
	if err != nil || p.Mode() != ModePlaintext {
		t.Fatalf("plaintext provider: mode=%v err=%v", modeOf(p), err)
	}
	ctx := context.Background()
	a, b := uuid.New(), uuid.New()
	purpose := crypto.PurposePersonIdentifier
	envelope, err := p.Encrypt(ctx, a, purpose, []byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	if len(envelope) < 16 || !bytes.Contains(envelope, []byte("x")) || envelope[len(envelope)-1] != 'x' {
		t.Fatalf("plaintext envelope is not readable or too short: %x", envelope)
	}
	got, err := p.Decrypt(ctx, a, purpose, envelope)
	if err != nil || string(got) != "x" {
		t.Fatalf("round trip: %q, %v", got, err)
	}
	for _, change := range []struct {
		tenant  uuid.UUID
		purpose crypto.Purpose
	}{
		{b, purpose},
		{a, crypto.PurposeBankAccount},
	} {
		if _, err := p.Decrypt(ctx, change.tenant, change.purpose, envelope); !errors.Is(err, crypto.ErrInvalidEnvelope) {
			t.Fatalf("wrong ownership accepted: %v", err)
		}
	}
	index, err := p.TenantIndex(ctx, a, purpose, "x")
	if err != nil || len(index) != crypto.BlindIndexSize {
		t.Fatalf("index: length=%d err=%v", len(index), err)
	}
	same, _ := p.TenantIndex(ctx, a, purpose, "x")
	otherTenant, _ := p.TenantIndex(ctx, b, purpose, "x")
	otherPurpose, _ := p.TenantIndex(ctx, a, crypto.PurposeBankAccount, "x")
	global, _ := p.GlobalIndex(ctx, purpose, "x")
	if !bytes.Equal(index, same) || bytes.Equal(index, otherTenant) || bytes.Equal(index, otherPurpose) || bytes.Equal(index, global) {
		t.Fatal("plaintext indexes are not deterministic and scope-separated")
	}
	if _, err := p.TenantIndex(ctx, uuid.Nil, purpose, "x"); err == nil {
		t.Fatal("nil tenant accepted")
	}
	if _, err := p.GlobalIndex(ctx, purpose, ""); err == nil {
		t.Fatal("empty index value accepted")
	}
}

func TestEnvelopeErrorsAndModeMismatch(t *testing.T) {
	on, err := New(true, testKey)
	if err != nil {
		t.Fatal(err)
	}
	off, err := New(false, "")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	tenant := uuid.New()
	purpose := crypto.PurposePersonIdentifier
	enc, _ := on.Encrypt(ctx, tenant, purpose, []byte("value"))
	plain, _ := off.Encrypt(ctx, tenant, purpose, []byte("value"))
	if _, err := on.Decrypt(ctx, tenant, purpose, plain); !errors.Is(err, ErrModeMismatch) {
		t.Fatalf("encrypted reading plaintext: %v", err)
	}
	if _, err := off.Decrypt(ctx, tenant, purpose, enc); !errors.Is(err, ErrModeMismatch) {
		t.Fatalf("plaintext reading encrypted: %v", err)
	}
	for _, invalid := range [][]byte{nil, plain[:15], append([]byte(nil), plain...)} {
		if len(invalid) == len(plain) {
			invalid[15] = '2' // unsupported version
		}
		if _, err := off.Decrypt(ctx, tenant, purpose, invalid); !errors.Is(err, crypto.ErrInvalidEnvelope) {
			t.Fatalf("invalid envelope accepted: %v", err)
		}
	}
	tampered := append([]byte(nil), plain...)
	tampered[len(tampered)-1] ^= 1
	if _, err := off.Decrypt(ctx, tenant, purpose, tampered); !errors.Is(err, crypto.ErrInvalidEnvelope) {
		t.Fatalf("corruption accepted: %v", err)
	}
}

func TestConfigurationValidation(t *testing.T) {
	t.Setenv(EnabledEnv, "yes")
	if _, err := NewFromEnv(); err == nil {
		t.Fatal("invalid enabled value accepted")
	}
	t.Setenv(EnabledEnv, "TRUE")
	if _, err := NewFromEnv(); err == nil {
		t.Fatal("uppercase enabled value accepted")
	}
	t.Setenv(EnabledEnv, "true")
	t.Setenv(localkey.MasterKeyEnv, "")
	if _, err := NewFromEnv(); err == nil {
		t.Fatal("missing key accepted")
	}
	if _, err := New(true, "abcd"); err == nil {
		t.Fatal("short key accepted")
	}
	if _, err := New(true, "not-hex"); err == nil {
		t.Fatal("invalid key accepted")
	}
}

func modeOf(p Provider) string {
	if p == nil {
		return "<nil>"
	}
	return p.Mode()
}
