package demo

import (
	"testing"

	"github.com/google/uuid"

	documentapp "github.com/celikbros/kapsora/internal/document/application"
	"github.com/celikbros/kapsora/internal/identity"
)

func TestSeedDocumentProviderContextCarriesSelectedOperationProvenance(t *testing.T) {
	tenant, actor, provider := uuid.New(), uuid.New(), uuid.New()
	rc := rcDocumentOrganization(tenant, actor, provider,
		documentapp.PermissionRead, documentapp.PermissionLink)
	if rc.App != identity.AppProvider || rc.TenantID != tenant || rc.Principal.ActorID != actor ||
		!documentapp.OperationAllowed(rc, documentapp.PermissionLink) ||
		!documentapp.OperationAllowed(rc, documentapp.PermissionRead) ||
		documentapp.OperationAllowed(rc, documentapp.PermissionUpload) {
		t.Fatalf("seed document operation context is unbound: %+v", rc)
	}
	if grants := rc.PermissionScopes[documentapp.PermissionLink]; len(grants) != 1 ||
		grants[0].Type != "ORGANIZATION" || !grants[0].ID.Valid || grants[0].ID.UUID != provider {
		t.Fatalf("seed link source does not name provider: %+v", grants)
	}
}
