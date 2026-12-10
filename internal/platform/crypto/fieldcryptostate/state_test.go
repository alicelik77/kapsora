package fieldcryptostate

import (
	"context"
	"errors"
	"math/rand/v2"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	auditpg "github.com/celikbros/kapsora/internal/audit/postgres"
	"github.com/celikbros/kapsora/internal/identity"
	orgapp "github.com/celikbros/kapsora/internal/organization/application"
	orgdomain "github.com/celikbros/kapsora/internal/organization/domain"
	"github.com/celikbros/kapsora/internal/organization/domain/domaintest"
	orgpg "github.com/celikbros/kapsora/internal/organization/infrastructure/postgres"
	partyapp "github.com/celikbros/kapsora/internal/party/application"
	partydomain "github.com/celikbros/kapsora/internal/party/domain"
	partypg "github.com/celikbros/kapsora/internal/party/infrastructure/postgres"
	"github.com/celikbros/kapsora/internal/platform/crypto"
	"github.com/celikbros/kapsora/internal/platform/crypto/fieldcrypto"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
	"github.com/celikbros/kapsora/internal/platform/httpx"
)

const keyA = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"
const keyB = "101112131415161718191a1b1c1d1e1f202122232425262728292a2b2c2d2e2f"

func provider(t *testing.T, on bool, key string) fieldcrypto.Provider {
	t.Helper()
	p, err := fieldcrypto.New(on, key)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPlaintextFreshOnlyAndModePinned(t *testing.T) {
	h := dbtest.New(t)
	ctx := context.Background()
	off := provider(t, false, "")
	if err := Ensure(ctx, h.App, off); err != nil {
		t.Fatal(err)
	}
	if err := Ensure(ctx, h.App, off); err != nil {
		t.Fatal(err)
	}
	if err := Ensure(ctx, h.App, provider(t, true, keyA)); err == nil || !strings.Contains(err.Error(), "mode") {
		t.Fatalf("mode flip: %v", err)
	}
	var mode string
	if err := h.Admin.QueryRow(ctx, `SELECT mode FROM platform.field_crypto_state`).Scan(&mode); err != nil || mode != fieldcrypto.ModePlaintext {
		t.Fatalf("persisted mode %q: %v", mode, err)
	}

	populated := dbtest.New(t)
	populated.CreateTenant("off-rejected")
	if err := Ensure(ctx, populated.App, off); err == nil || !strings.Contains(err.Error(), "fresh") {
		t.Fatalf("populated plaintext: %v", err)
	}
}

func TestEncryptedVerifierAndLegacyAdoption(t *testing.T) {
	h := dbtest.New(t)
	ctx := context.Background()
	on := provider(t, true, keyA)
	// A populated pre-marker database is accepted only after existing envelopes
	// decrypt with the configured key.
	h.CreateTenant("legacy-encrypted")
	cipher, err := on.Encrypt(ctx, uuid.Nil, crypto.PurposeOrganizationTax, []byte("1234567890"))
	if err != nil {
		t.Fatal(err)
	}
	h.AdminExec(`INSERT INTO directory.organization (legal_name, display_name, organization_kind, tax_number_cipher, tax_number_hash) VALUES ('Legacy', 'Legacy', 'OTHER', $1, $2)`, cipher, make([]byte, 32))
	if err := Ensure(ctx, h.App, provider(t, true, keyB)); err == nil || !strings.Contains(err.Error(), "cannot be decrypted") {
		t.Fatalf("legacy wrong key: %v", err)
	}
	if err := Ensure(ctx, h.App, on); err != nil {
		t.Fatal(err)
	}
	if err := Ensure(ctx, h.App, on); err != nil {
		t.Fatal(err)
	}
	if err := Ensure(ctx, h.App, provider(t, true, keyB)); err == nil || !strings.Contains(err.Error(), "master key") {
		t.Fatalf("bound wrong key: %v", err)
	}
	if err := Ensure(ctx, h.App, provider(t, false, "")); err == nil || !strings.Contains(err.Error(), "mode") {
		t.Fatalf("encrypted to plain: %v", err)
	}
}

func TestConcurrentInitializers(t *testing.T) {
	h := dbtest.New(t)
	on := provider(t, true, keyA)
	var wg sync.WaitGroup
	results := make(chan error, 4)
	for range 4 {
		wg.Add(1)
		go func() { defer wg.Done(); results <- Ensure(context.Background(), h.App, on) }()
	}
	wg.Wait()
	close(results)
	for err := range results {
		if err != nil {
			t.Fatal(err)
		}
	}
	var n int
	if err := h.Admin.QueryRow(context.Background(), `SELECT count(*) FROM platform.field_crypto_state`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("state rows %d: %v", n, err)
	}
}

func TestLegacyChecksEveryTenantCipher(t *testing.T) {
	h := dbtest.New(t)
	ctx := context.Background()
	a := provider(t, true, keyA)
	b := provider(t, true, keyB)
	for i, key := range []fieldcrypto.Provider{a, b} {
		tenant := h.CreateTenant([]string{"legacy-a", "legacy-b"}[i])
		h.AdminExec(`INSERT INTO party.identifier_type(tenant_id, code, display_name) VALUES ($1, 'TCKN', 'TCKN')`, tenant)
		var person uuid.UUID
		if err := h.Admin.QueryRow(ctx, `INSERT INTO party.person(tenant_id, first_name, last_name, normalized_name) VALUES ($1, 'Test', 'Person', 'TEST PERSON') RETURNING id`, tenant).Scan(&person); err != nil {
			t.Fatal(err)
		}
		cipher, err := key.Encrypt(ctx, tenant, crypto.PurposePersonIdentifier, []byte("12345678901"))
		if err != nil {
			t.Fatal(err)
		}
		h.AdminExec(`INSERT INTO party.person_identifier(tenant_id, person_id, identifier_type, identifier_cipher, identifier_hash, masked_value) VALUES ($1, $2, 'TCKN', $3, $4, '***')`, tenant, person, cipher, make([]byte, 32))
	}
	if err := Ensure(ctx, h.App, a); err == nil || !strings.Contains(err.Error(), "cannot be decrypted") {
		t.Fatalf("mixed legacy keys: %v", err)
	}
	var count int
	if err := h.Admin.QueryRow(ctx, `SELECT count(*) FROM platform.field_crypto_state`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("state after failed adoption %d: %v", count, err)
	}
}

func TestPlaintextRealServicesIdentifiersAndOrganizations(t *testing.T) {
	h := dbtest.New(t)
	ctx := context.Background()
	plain := provider(t, false, "")
	if err := Ensure(ctx, h.App, plain); err != nil {
		t.Fatal(err)
	}
	first := h.CreateTenant("plain-first")
	second := h.CreateTenant("plain-second")
	actor := h.CreateActor("plain-actor", "Plain Actor")
	for _, tenant := range []uuid.UUID{first, second} {
		h.AdminExec(`INSERT INTO party.identifier_type(tenant_id, code, display_name) VALUES ($1, 'TCKN', 'TCKN')`, tenant)
	}
	cursors, err := httpx.NewCursorCodec([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	party, err := partyapp.New(partyapp.Deps{Pool: h.App, Repo: partypg.New(), Cipher: plain, Index: plain, Audit: auditpg.New(), Cursors: cursors})
	if err != nil {
		t.Fatal(err)
	}
	organizations, err := orgapp.New(orgapp.Deps{Pool: h.App, Repo: orgpg.New(), Cipher: plain, Index: plain, Audit: auditpg.New(), Cursors: cursors})
	if err != nil {
		t.Fatal(err)
	}
	rc := func(tenant uuid.UUID) identity.RequestContext {
		return identity.RequestContext{TenantID: tenant, MembershipID: uuid.New(), Principal: identity.Principal{ActorID: actor}, StepUpValid: true,
			Permissions: map[string]struct{}{"member.read": {}, "member.manage": {}, "member.identifier.search": {}, "organization.read": {}, "organization.manage": {}}}
	}
	random := rand.New(rand.NewPCG(21, 34))
	tckn := domaintest.GenerateTCKN(random)
	person, err := party.Create(ctx, rc(first), partydomain.NewPerson{FirstName: "Plain", LastName: "Member", Identifiers: []partydomain.SubmittedIdentifier{{Type: partydomain.TypeTCKN, Value: tckn, Primary: true}}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := party.Get(ctx, rc(first), person.ID)
	if err != nil || got.ID != person.ID {
		t.Fatalf("party get: %+v, %v", got, err)
	}
	found, err := party.SearchByIdentifier(ctx, rc(first), partyapp.SearchInput{Type: partydomain.TypeTCKN, Value: tckn})
	if err != nil || found.ID != person.ID {
		t.Fatalf("party search: %+v, %v", found, err)
	}
	if _, err := party.Create(ctx, rc(first), partydomain.NewPerson{FirstName: "Other", LastName: "Member", Identifiers: []partydomain.SubmittedIdentifier{{Type: partydomain.TypeTCKN, Value: tckn}}}); !errors.Is(err, partyapp.ErrIdentifierTaken) {
		t.Fatalf("party duplicate: %v", err)
	}
	if _, err := party.SearchByIdentifier(ctx, rc(second), partyapp.SearchInput{Type: partydomain.TypeTCKN, Value: tckn}); !errors.Is(err, partyapp.ErrPersonNotFound) {
		t.Fatalf("cross-tenant search: %v", err)
	}
	var personEnvelope []byte
	if err := h.Admin.QueryRow(ctx, `SELECT identifier_cipher FROM party.person_identifier WHERE tenant_id = $1`, first).Scan(&personEnvelope); err != nil || !strings.HasPrefix(string(personEnvelope), "KAPSORA-PLAIN-V1") {
		t.Fatalf("person envelope marker: %v", err)
	}

	vkn := domaintest.GenerateVKN(random)
	newOrg := orgdomain.NewOrganization{LegalName: "Plain Provider", DisplayName: "Plain Provider", OrganizationKind: "PROVIDER", RelationshipRole: "PROVIDER", Identifiers: []orgdomain.Identifier{{Type: orgdomain.IdentifierVKN, Value: vkn, Primary: true}}}
	one, err := organizations.Create(ctx, rc(first), newOrg)
	if err != nil {
		t.Fatal(err)
	}
	two, err := organizations.Create(ctx, rc(second), newOrg)
	if err != nil {
		t.Fatal(err)
	}
	if one.OrganizationID != two.OrganizationID || one.ID == two.ID {
		t.Fatalf("global dedup: %+v / %+v", one, two)
	}
	readOrg, err := organizations.Get(ctx, rc(first), one.ID)
	if err != nil || readOrg.OrganizationID != one.OrganizationID {
		t.Fatalf("organization get: %+v, %v", readOrg, err)
	}
	var orgEnvelope []byte
	if err := h.Admin.QueryRow(ctx, `SELECT tax_number_cipher FROM directory.organization WHERE id = $1`, one.OrganizationID).Scan(&orgEnvelope); err != nil || !strings.HasPrefix(string(orgEnvelope), "KAPSORA-PLAIN-V1") {
		t.Fatalf("organization envelope marker: %v", err)
	}
}
