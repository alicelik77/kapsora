package dbtests

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/platform/dbmigrate"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

func TestInvoiceDocumentProtectionMigrationBackfillsExactPairsAndRestrictsWrites(t *testing.T) {
	h := dbtest.NewAtVersion(t, 72)
	ctx := context.Background()
	a := h.CreateTenant("INVOICE_PROTECT_A")
	b := h.CreateTenant("INVOICE_PROTECT_B")
	provider := h.CreateTenantOrganization(a, "Invoice protection provider", "PROVIDER")
	objects := make([]uuid.UUID, 3)
	for i := range objects {
		if err := h.Admin.QueryRow(ctx, `INSERT INTO document.object
			(tenant_id,object_key,original_filename,content_type,classification)
			VALUES($1,$2,'invoice.pdf','application/pdf','PERSONAL') RETURNING id`,
			a, uuid.NewString()).Scan(&objects[i]); err != nil {
			t.Fatal(err)
		}
	}
	var otherObject uuid.UUID
	if err := h.Admin.QueryRow(ctx, `INSERT INTO document.object
		(tenant_id,object_key,original_filename,content_type,classification)
		VALUES($1,$2,'other.pdf','application/pdf','PERSONAL') RETURNING id`,
		b, uuid.NewString()).Scan(&otherObject); err != nil {
		t.Fatal(err)
	}
	insertInvoice := func(number string, document *uuid.UUID) uuid.UUID {
		t.Helper()
		var id uuid.UUID
		if err := h.Admin.QueryRow(ctx, `INSERT INTO billing.invoice
			(tenant_id,provider_organization_id,invoice_number,invoice_date,fiscal_year,
			provider_tax_id_hash,line_extension_amount,tax_amount,payable_amount,document_id)
			VALUES($1,$2,$3,'2026-03-17',2026,sha256($3::text::bytea),1,0,1,$4)
			RETURNING id`, a, provider, number, document).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	active := insertInvoice("PROTECT-ACTIVE", nil)
	header := insertInvoice("PROTECT-HEADER", &objects[1])
	overlap := insertInvoice("PROTECT-OVERLAP", &objects[2])
	dangling := uuid.New()
	for _, item := range []struct {
		object, invoice uuid.UUID
		code            string
	}{
		{objects[0], active, "SUPPORTING_DOCUMENT"},
		{objects[0], dangling, "OTHER_DOCUMENT"},
		{objects[2], overlap, "INVOICE"},
	} {
		if _, err := h.Admin.Exec(ctx, `INSERT INTO document.link
			(tenant_id,object_id,aggregate_type,aggregate_id,document_type_code)
			VALUES($1,$2,'INVOICE',$3,$4)`, a, item.object, item.invoice, item.code); err != nil {
			t.Fatal(err)
		}
	}
	status, err := dbmigrate.UpTo(h.AdminURL, 73)
	if err != nil || status.Version != 73 || status.Dirty {
		t.Fatalf("upgrade: %+v %v", status, err)
	}
	rows, err := h.Admin.Query(ctx, `SELECT object_id,invoice_id FROM document.invoice_protection
		WHERE tenant_id=$1 ORDER BY object_id,invoice_id`, a)
	if err != nil {
		t.Fatal(err)
	}
	got := map[[2]uuid.UUID]bool{}
	for rows.Next() {
		var object, invoice uuid.UUID
		if err := rows.Scan(&object, &invoice); err != nil {
			t.Fatal(err)
		}
		got[[2]uuid.UUID{object, invoice}] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	want := [][2]uuid.UUID{{objects[0], active}, {objects[0], dangling},
		{objects[1], header}, {objects[2], overlap}}
	if len(got) != len(want) {
		t.Fatalf("backfilled %d exact pairs, want %d", len(got), len(want))
	}
	for _, pair := range want {
		if !got[pair] {
			t.Fatalf("missing exact pair %v", pair)
		}
	}
	for _, item := range []struct {
		tenant uuid.UUID
		count  int
	}{{a, 4}, {b, 0}} {
		if err := h.AppTx(item.tenant, func(ctx context.Context, tx pgx.Tx) error {
			var count int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM document.invoice_protection`).Scan(&count); err != nil {
				return err
			}
			if count != item.count {
				t.Errorf("tenant %s saw %d pairs, want %d", item.tenant, count, item.count)
			}
			_, err := tx.Exec(ctx, `INSERT INTO document.invoice_protection(tenant_id,object_id,invoice_id)
				VALUES($1,$2,$3) ON CONFLICT DO NOTHING`, item.tenant,
				map[bool]uuid.UUID{true: objects[0], false: otherObject}[item.tenant == a], uuid.New())
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	for _, query := range []string{
		`UPDATE document.invoice_protection SET invoice_id=$3 WHERE tenant_id=$1 AND object_id=$2`,
		`DELETE FROM document.invoice_protection WHERE tenant_id=$1 AND object_id=$2 AND invoice_id=$3`,
	} {
		err := h.AppTx(a, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, query, a, objects[0], active)
			return err
		})
		dbtest.ExpectSQLState(t, err, dbtest.SQLStateInsufficientPrivilege, "append-only app grant")
	}
	_, err = h.Admin.Exec(ctx, `INSERT INTO document.invoice_protection(tenant_id,object_id,invoice_id)
		VALUES($1,$2,$3)`, a, otherObject, uuid.New())
	dbtest.ExpectSQLState(t, err, dbtest.SQLStateForeignKeyViolation, "cross-tenant logical object")
}
