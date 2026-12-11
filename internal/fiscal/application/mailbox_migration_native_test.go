package application_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/celikbros/kapsora/db/migrations"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

func TestSyntheticMailboxMigrationRoundTrip(t *testing.T) {
	h := dbtest.NewAtVersion(t, 90)
	ctx := context.Background()
	for _, name := range []string{"000090_fiscal_synthetic_mailbox.down.sql", "000090_fiscal_synthetic_mailbox.up.sql"} {
		var body []byte
		var err error
		if name == "000090_fiscal_synthetic_mailbox.up.sql" {
			body, err = migrations.FS.ReadFile(name)
		} else {
			body, err = os.ReadFile(filepath.Join("..", "..", "..", "db", "migrations", name))
		}
		if err != nil {
			t.Fatal(err)
		}
		if _, err = h.Admin.Exec(ctx, string(body)); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	var found bool
	if err := h.Admin.QueryRow(ctx, `SELECT to_regclass('fiscal.mock_mailbox') IS NOT NULL`).Scan(&found); err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Fatal("mock mailbox table missing after rollback and reapply")
	}
}
