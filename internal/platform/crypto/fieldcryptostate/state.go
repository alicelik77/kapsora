// Package fieldcryptostate binds a database to its field encryption mode and key.
package fieldcryptostate

import (
	"bytes"
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/celikbros/kapsora/internal/platform/crypto"
	"github.com/celikbros/kapsora/internal/platform/crypto/fieldcrypto"
)

const verifierPurpose crypto.Purpose = "platform.field_crypto_state.verifier.v1"
const verifierText = "kapsora-field-crypto-key-verifier-v1"

// Ensure must run before a process serves requests or writes jobs. It serializes
// concurrent initializers and never changes a previously selected mode.
func Ensure(ctx context.Context, pool *pgxpool.Pool, provider fieldcrypto.Provider) error {
	if pool == nil || provider == nil {
		return errors.New("field crypto state: pool and provider are required")
	}
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return fmt.Errorf("field crypto state: begin: %w", err)
	}
	// Commit closes the transaction; rollback is best-effort on the error paths.
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(741074, 1)`); err != nil {
		return fmt.Errorf("field crypto state: lock: %w", err)
	}
	var mode string
	var verifier []byte
	err = tx.QueryRow(ctx, `SELECT mode, key_verifier FROM platform.field_crypto_state WHERE singleton`).Scan(&mode, &verifier)
	switch {
	case err == nil:
		if mode != provider.Mode() {
			return fmt.Errorf("field crypto state: database mode %q differs from configured mode %q; changing modes requires an explicit data migration", mode, provider.Mode())
		}
		if mode == fieldcrypto.ModeEncrypted {
			if err := verify(ctx, provider, verifier); err != nil {
				return err
			}
		}
	case errors.Is(err, pgx.ErrNoRows):
		if provider.Mode() == fieldcrypto.ModePlaintext {
			var populated bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM platform.tenant) OR EXISTS (SELECT 1 FROM directory.organization)`).Scan(&populated); err != nil {
				return fmt.Errorf("field crypto state: check existing data: %w", err)
			}
			if populated {
				return errors.New("field crypto state: plaintext mode requires a fresh database with no tenants or organizations; changing existing data requires an explicit migration")
			}
		} else if provider.Mode() == fieldcrypto.ModeEncrypted {
			if err := verifyLegacy(ctx, tx, provider); err != nil {
				return err
			}
			verifier, err = provider.Encrypt(ctx, uuid.Nil, verifierPurpose, []byte(verifierText))
			if err != nil {
				return fmt.Errorf("field crypto state: create key verifier: %w", err)
			}
		} else {
			return fmt.Errorf("field crypto state: unknown mode %q", provider.Mode())
		}
		if _, err := tx.Exec(ctx, `INSERT INTO platform.field_crypto_state(singleton, mode, key_verifier) VALUES (true, $1, $2)`, provider.Mode(), verifier); err != nil {
			return fmt.Errorf("field crypto state: record mode: %w", err)
		}
	default:
		return fmt.Errorf("field crypto state: read: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("field crypto state: commit: %w", err)
	}
	return nil
}

func verify(ctx context.Context, provider fieldcrypto.Provider, verifier []byte) error {
	plain, err := provider.Decrypt(ctx, uuid.Nil, verifierPurpose, verifier)
	if err != nil || !bytes.Equal(plain, []byte(verifierText)) {
		return errors.New("field crypto state: configured master key does not match this database")
	}
	return nil
}

type protectedColumn struct {
	table, column string
	purpose       crypto.Purpose
}

var globalColumns = []protectedColumn{
	{"directory.organization", "tax_number_cipher", crypto.PurposeOrganizationTax},
}

var tenantColumns = []protectedColumn{
	{"party.person_identifier", "identifier_cipher", crypto.PurposePersonIdentifier},
	{"party.import_row", "identifier_cipher", crypto.PurposePersonIdentifier},
	{"provider.practitioner", "registration_number_cipher", crypto.PurposePractitionerRegistration},
	{"party.person_contact", "value_enc", crypto.PurposePersonContact},
	{"billing.reimbursement", "bank_account_ref_enc", crypto.PurposeBankAccount},
	{"iam.tenant_invitation", "contact_cipher", crypto.PurposeInvitationContact},
	{"iam.tenant_invitation", "delivery_cipher", crypto.PurposeInvitationDelivery},
}

// A missing state row predates this feature. Check every protected envelope rather
// than treating a single successful decrypt as proof for a legacy database.
func verifyLegacy(ctx context.Context, tx pgx.Tx, provider fieldcrypto.Provider) error {
	for _, c := range globalColumns {
		if err := scanColumn(ctx, tx, provider, uuid.Nil, c); err != nil {
			return err
		}
	}
	var last uuid.UUID
	for {
		rows, err := tx.Query(ctx, `SELECT id FROM platform.tenant WHERE id > $1 ORDER BY id LIMIT 256`, last)
		if err != nil {
			return fmt.Errorf("field crypto state: list tenants: %w", err)
		}
		tenants := make([]uuid.UUID, 0, 256)
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			tenants = append(tenants, id)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		for _, tenant := range tenants {
			if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, tenant.String()); err != nil {
				return err
			}
			for _, c := range tenantColumns {
				if err := scanColumn(ctx, tx, provider, tenant, c); err != nil {
					return err
				}
			}
		}
		if len(tenants) < 256 {
			break
		}
		last = tenants[len(tenants)-1]
	}
	return nil
}

func scanColumn(ctx context.Context, tx pgx.Tx, provider fieldcrypto.Provider, tenant uuid.UUID, c protectedColumn) error {
	// Identifiers are fixed literals above, never interpolated from user input.
	query := `SELECT ` + c.column + ` FROM ` + c.table + ` WHERE ` + c.column + ` IS NOT NULL`
	if tenant != uuid.Nil {
		query += ` AND tenant_id = $1`
	}
	var rows pgx.Rows
	var err error
	if tenant == uuid.Nil {
		rows, err = tx.Query(ctx, query)
	} else {
		rows, err = tx.Query(ctx, query, tenant)
	}
	if err != nil {
		return fmt.Errorf("field crypto state: scan %s.%s: %w", c.table, c.column, err)
	}
	defer rows.Close()
	for rows.Next() {
		var envelope []byte
		if err := rows.Scan(&envelope); err != nil {
			return err
		}
		if _, err := provider.Decrypt(ctx, tenant, c.purpose, envelope); err != nil {
			return fmt.Errorf("field crypto state: existing %s.%s cannot be decrypted with the configured master key", c.table, c.column)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("field crypto state: scan %s.%s: %w", c.table, c.column, err)
	}
	return nil
}
