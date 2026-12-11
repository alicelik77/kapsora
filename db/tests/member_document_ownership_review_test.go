package dbtests

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/platform/dbmigrate"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

func memberDocumentReviewInsertPerson(t *testing.T, h *dbtest.Harness, tenant uuid.UUID) uuid.UUID {
	t.Helper()
	var person uuid.UUID
	if err := h.Admin.QueryRow(context.Background(), `INSERT INTO party.person
		(tenant_id,first_name,last_name,normalized_name)
		VALUES($1,'Document','Owner','document owner') RETURNING id`, tenant).Scan(&person); err != nil {
		t.Fatal(err)
	}
	return person
}

func TestMemberDocumentOwnershipReviewCompositeForeignKeyAndImmutability(t *testing.T) {
	h := dbtest.New(t)
	tenantA := h.CreateTenant("DOC_OWNER_A")
	tenantB := h.CreateTenant("DOC_OWNER_B")
	personA := memberDocumentReviewInsertPerson(t, h, tenantA)
	personB := memberDocumentReviewInsertPerson(t, h, tenantB)
	orgA := h.CreateTenantOrganization(tenantA, "Document provider A", "PROVIDER")
	ctx := context.Background()
	insert := func(owner *uuid.UUID, organization *uuid.UUID) (uuid.UUID, error) {
		t.Helper()
		var id uuid.UUID
		err := h.Admin.QueryRow(ctx, `INSERT INTO document.object
			(tenant_id,owner_person_id,owner_tenant_organization_id,object_key,
			 original_filename,content_type,uploaded_at)
			VALUES($1,$2,$3,$4,'private.pdf','application/pdf',clock_timestamp()) RETURNING id`,
			tenantA, owner, organization, "member-review/"+uuid.NewString()).Scan(&id)
		return id, err
	}
	id, err := insert(&personA, nil)
	if err != nil {
		t.Fatalf("own person object: %v", err)
	}
	if _, err := insert(&personB, nil); err == nil {
		t.Fatal("cross-tenant person owner passed composite foreign key")
	}
	if _, err := insert(&personA, &orgA); err == nil {
		t.Fatal("person and organization dual ownership passed check constraint")
	}
	legacy, err := insert(nil, nil)
	if err != nil {
		t.Fatalf("legacy unbound object: %v", err)
	}
	if _, err := h.Admin.Exec(ctx, `UPDATE document.object SET owner_person_id=$1
		WHERE tenant_id=$2 AND id=$3`, personB, tenantA, id); err == nil {
		t.Fatal("bound person owner was mutable")
	}
	if _, err := h.Admin.Exec(ctx, `UPDATE document.object SET owner_person_id=$1
		WHERE tenant_id=$2 AND id=$3`, personA, tenantA, legacy); err == nil {
		t.Fatal("legacy unbound person owner was assignable without remediation")
	}
	if _, err := h.Admin.Exec(ctx, `UPDATE document.object SET scan_status='SCANNING'
		WHERE tenant_id=$1 AND id=$2`, tenantA, id); err != nil {
		t.Fatalf("worker scan transition blocked by owner trigger: %v", err)
	}
	var owner uuid.UUID
	if err := h.Admin.QueryRow(ctx, `SELECT owner_person_id FROM document.object
		WHERE tenant_id=$1 AND id=$2`, tenantA, id).Scan(&owner); err != nil || owner != personA {
		t.Fatalf("scan transition changed stored owner: owner=%s err=%v", owner, err)
	}
}

func TestMemberDocumentOwnershipReviewMigrationPreservesLegacyUnbound(t *testing.T) {
	h := dbtest.NewAtVersion(t, 70)
	tenant := h.CreateTenant("DOC_OWNER_UPGRADE")
	var id uuid.UUID
	if err := h.Admin.QueryRow(context.Background(), `INSERT INTO document.object
		(tenant_id,object_key,original_filename,content_type,uploaded_at)
		VALUES($1,$2,'legacy.pdf','application/pdf',clock_timestamp()) RETURNING id`,
		tenant, "member-review/"+uuid.NewString()).Scan(&id); err != nil {
		t.Fatal(err)
	}
	state, err := dbmigrate.UpTo(h.AdminURL, 71)
	if err != nil || state.Version != 71 || state.Dirty {
		t.Fatalf("migration 70 -> 71: state=%+v err=%v", state, err)
	}
	var owner *uuid.UUID
	if err := h.Admin.QueryRow(context.Background(), `SELECT owner_person_id FROM document.object
		WHERE tenant_id=$1 AND id=$2`, tenant, id).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	if owner != nil {
		t.Fatalf("legacy object inferred person owner %s", *owner)
	}
}
