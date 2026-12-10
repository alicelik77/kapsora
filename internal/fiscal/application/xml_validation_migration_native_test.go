package application_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/celikbros/kapsora/db/migrations"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

func TestXMLValidationMigrationRoundTrip(t *testing.T) {
	h := dbtest.NewAtVersion(t, 91)
	for _, name := range []string{"000091_fiscal_xml_validation.down.sql", "000091_fiscal_xml_validation.up.sql"} {
		var body []byte
		var err error
		if name == "000091_fiscal_xml_validation.up.sql" {
			body, err = migrations.FS.ReadFile(name)
		} else {
			body, err = os.ReadFile(filepath.Join("..", "..", "..", "db", "migrations", name))
		}
		if err != nil {
			t.Fatal(err)
		}
		if _, err = h.Admin.Exec(t.Context(), string(body)); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	var tables int
	if err := h.Admin.QueryRow(t.Context(), `SELECT count(*) FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='fiscal' AND c.relname IN ('xml_validation_evidence','xml_validation_attempt') AND c.relrowsecurity AND c.relforcerowsecurity`).Scan(&tables); err != nil || tables != 2 {
		t.Fatalf("reapplied evidence RLS tables: %d %v", tables, err)
	}
}
