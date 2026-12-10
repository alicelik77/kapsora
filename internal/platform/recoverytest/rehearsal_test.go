package recoverytest

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/celikbros/kapsora/internal/platform/crypto"
	"github.com/celikbros/kapsora/internal/platform/crypto/localkey"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
	"github.com/celikbros/kapsora/internal/platform/objectstore"
)

const (
	securePayload     = "synthetic secure recovery bytes"
	quarantinePayload = "synthetic unscanned recovery bytes"
	identifierValue   = "SYNTHETIC-RECOVERY-IDENTIFIER"
)

// TestSyntheticLocalRestoreRehearsal is an offline, disposable logical restore.
// It never targets a named application database or an existing storage directory.
func TestSyntheticLocalRestoreRehearsal(t *testing.T) {
	var sourceName, targetName, workspacePath string
	t.Cleanup(func() {
		// Registered before dbtest and TempDir so it runs after their cleanup.
		if sourceName == "" || targetName == "" {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		maintenance, err := pgx.Connect(ctx, os.Getenv(dbtest.AdminURLEnv))
		if err != nil {
			t.Errorf("cannot verify disposable database cleanup: %T", err)
			return
		}
		defer func() { _ = maintenance.Close(ctx) }()
		for _, name := range []string{sourceName, targetName} {
			var exists bool
			if err := maintenance.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname=$1)`, name).Scan(&exists); err != nil || exists {
				t.Errorf("disposable database cleanup not verified for %s", name)
			}
		}
		if workspacePath != "" {
			if _, err := os.Stat(workspacePath); !errors.Is(err, os.ErrNotExist) {
				t.Error("owned temporary recovery tree was not removed")
			}
		}
	})
	tools := pgTools(t)
	source := dbtest.New(t)
	sourceName = source.DBName
	target := dbtest.New(t)
	targetName = target.DBName
	verifyDistinctOwnedDatabases(t, source, target)
	workspace := t.TempDir()
	workspacePath = workspace
	sourceHome := ownedDir(t, workspace, "source")
	targetHome := ownedDir(t, workspace, "target")
	archive := ownedPath(t, workspace, "checkpoint.dump")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	sourceStore, err := objectstore.NewLocal(objectstore.LocalOptions{Home: sourceHome})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sourceStore.Close() }()
	secureKey, err := objectstore.NewRandomID()
	if err != nil {
		t.Fatal(err)
	}
	quarantineKey, err := objectstore.NewRandomID()
	if err != nil {
		t.Fatal(err)
	}
	if err := sourceStore.Write(ctx, "secure", secureKey, []byte(securePayload), "text/plain"); err != nil {
		t.Fatal(err)
	}
	if err := sourceStore.Write(ctx, "quarantine", quarantineKey, []byte(quarantinePayload), "text/plain"); err != nil {
		t.Fatal(err)
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	defer clear(key)
	cipher, err := localkey.New(key)
	if err != nil {
		t.Fatal(err)
	}
	wrongKey := make([]byte, 32)
	if _, err := rand.Read(wrongKey); err != nil {
		t.Fatal(err)
	}
	defer clear(wrongKey)
	wrongCipher, err := localkey.New(wrongKey)
	if err != nil {
		t.Fatal(err)
	}
	tenant := source.CreateTenant("RCV" + uuid.NewString()[:8])
	person := uuid.New()
	canonical := uuid.New()
	alias := uuid.New()
	quarantine := uuid.New()
	link := uuid.New()
	enc, err := cipher.Encrypt(ctx, tenant, crypto.PurposePersonIdentifier, []byte(identifierValue))
	if err != nil {
		t.Fatal(err)
	}
	index, err := cipher.TenantIndex(ctx, tenant, crypto.PurposePersonIdentifier, identifierValue)
	if err != nil {
		t.Fatal(err)
	}
	secureDigest := sha256.Sum256([]byte(securePayload))
	quarantineDigest := sha256.Sum256([]byte(quarantinePayload))
	source.AdminExec(`INSERT INTO party.person (id,tenant_id,first_name,last_name,normalized_name)
		VALUES ($1,$2,'Synthetic','Recovery','synthetic recovery')`, person, tenant)
	source.AdminExec(`INSERT INTO party.identifier_type (tenant_id,code,display_name)
		VALUES ($1,'RECOVERY_ID','Synthetic recovery ID')`, tenant)
	source.AdminExec(`INSERT INTO party.person_identifier
		(tenant_id,person_id,identifier_type,identifier_cipher,identifier_hash,masked_value,is_primary)
		VALUES ($1,$2,'RECOVERY_ID',$3,$4,'SYN****',true)`, tenant, person, enc, index)
	source.AdminExec(`INSERT INTO document.object
		(id,tenant_id,object_key,bucket,classification,original_filename,content_type,byte_size,sha256,scan_status)
		VALUES ($1,$2,$3,'secure','INTERNAL','recovery.txt','text/plain',$4,$5,'CLEAN')`,
		canonical, tenant, secureKey, len(securePayload), secureDigest[:])
	source.AdminExec(`INSERT INTO document.object
		(id,tenant_id,object_key,bucket,classification,original_filename,content_type,byte_size,sha256,scan_status,duplicate_of_object_id)
		VALUES ($1,$2,$3,'secure','INTERNAL','recovery-duplicate.txt','text/plain',$5,$6,'CLEAN',$4)`,
		alias, tenant, secureKey, canonical, len(securePayload), secureDigest[:])
	source.AdminExec(`INSERT INTO document.object
		(id,tenant_id,object_key,bucket,classification,original_filename,content_type,scan_status)
		VALUES ($1,$2,$3,'quarantine','INTERNAL','pending.txt','text/plain','PENDING')`,
		quarantine, tenant, quarantineKey)
	source.AdminExec(`INSERT INTO document.version
		(tenant_id,object_id,version_no,byte_size,content_type)
		VALUES ($1,$2,1,$3,'text/plain')`, tenant, canonical, len(securePayload))
	source.AdminExec(`INSERT INTO document.link
		(id,tenant_id,object_id,aggregate_type,aggregate_id,document_type_code,required_permission)
		VALUES ($1,$2,$3,'PERSON',$4,'RECOVERY_FILE','document.read')`, link, tenant, alias, person)
	source.AdminExec(`INSERT INTO audit.event
		(tenant_id,event_category,action_code,resource_type,resource_id,outcome,detail_json)
		VALUES ($1,'BUSINESS','recovery.synthetic.checkpoint','PERSON',$2,'SUCCESS',$3::jsonb)`,
		tenant, person, `{"exact_amount":"12.340000","document_links":1}`)
	checkpoint := time.Now().UTC()
	if err := sourceStore.Close(); err != nil {
		t.Fatal(err)
	}
	// No source write or worker runs after this checkpoint. Both artifacts are
	// copied while the owned fixture is quiescent.
	if err := copyOwnedFile(t, sourceHome, targetHome, "secure", secureKey); err != nil {
		t.Fatal(err)
	}
	if err := copyOwnedFile(t, sourceHome, targetHome, "quarantine", quarantineKey); err != nil {
		t.Fatal(err)
	}
	dumpStarted := time.Now().UTC()
	runPG(t, ctx, tools.dump, source, "-Fc", "-f", archive)
	dumpEnded := time.Now().UTC()
	archiveHash := fileHash(t, archive)
	clearOwnedDestination(t, source, target)
	verifyDistinctOwnedDatabases(t, source, target)
	restoreStarted := time.Now().UTC()
	runPG(t, ctx, tools.restore, target, "--clean", "--if-exists", "--no-owner", "--exit-on-error", "-d", target.DBName, archive)
	targetStore, err := objectstore.NewLocal(objectstore.LocalOptions{Home: targetHome})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = targetStore.Close() }()
	assertRestoredRows(t, target, tenant, person, canonical, alias, quarantine, link, secureKey, quarantineKey, secureDigest[:], enc)
	plain, err := cipher.Decrypt(ctx, tenant, crypto.PurposePersonIdentifier, restoredCipher(t, target, tenant, person))
	if err != nil || string(plain) != identifierValue {
		t.Fatal("correct test key did not recover encrypted identifier")
	}
	_, wrongErr := wrongCipher.Decrypt(ctx, tenant, crypto.PurposePersonIdentifier, restoredCipher(t, target, tenant, person))
	if wrongErr == nil {
		t.Fatal("wrong test key recovered encrypted identifier")
	}
	assertFile(t, targetStore, "secure", secureKey, secureDigest)
	assertFile(t, targetStore, "quarantine", quarantineKey, quarantineDigest)
	readyAt := time.Now().UTC()
	// Negative controls affect only the disposable destination, after success.
	targetSecurePath := ownedPath(t, targetHome, "storage", "secure", secureKey)
	if err := os.WriteFile(targetSecurePath, []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	corruptRejected := !matchesFile(t, targetStore, "secure", secureKey, secureDigest)
	if err := os.Remove(targetSecurePath); err != nil {
		t.Fatal(err)
	}
	missingRejected := !matchesFile(t, targetStore, "secure", secureKey, secureDigest)
	if !corruptRejected || !missingRejected {
		t.Fatal("destination file negative controls were not detected")
	}
	assertSourceUnchanged(t, source, sourceHome, tenant, person, secureKey, quarantineKey, secureDigest, quarantineDigest, enc)
	got := map[string]any{
		"source_db": source.DBName, "target_db": target.DBName,
		"checkpoint_utc": checkpoint, "dump_started_utc": dumpStarted, "dump_ended_utc": dumpEnded,
		"restore_started_utc": restoreStarted, "ready_at_utc": readyAt,
		"archive_sha256": archiveHash, "secure_sha256": hex.EncodeToString(secureDigest[:]),
		"quarantine_sha256":  hex.EncodeToString(quarantineDigest[:]),
		"restore_elapsed_ms": readyAt.Sub(restoreStarted).Milliseconds(),
		"wrong_key_rejected": true, "missing_file_rejected": missingRejected,
		"corrupt_file_rejected": corruptRejected, "selected_source_artifacts_unchanged": true,
	}
	encoded, _ := json.Marshal(got)
	t.Logf("synthetic_local_restore_receipt=%s", encoded)
}

type pgBinaries struct{ dump, restore string }

var ownedDatabaseName = regexp.MustCompile(`^kapsora_test_[0-9a-f]{8}$`)

func verifyConnectedDatabase(t *testing.T, h *dbtest.Harness) {
	t.Helper()
	if !ownedDatabaseName.MatchString(h.DBName) || databaseName(t, h.AdminURL) != h.DBName {
		t.Fatal("disposable database name or URL does not match dbtest ownership")
	}
	ctx, cancel := h.Ctx()
	defer cancel()
	var actual string
	if err := h.Admin.QueryRow(ctx, `SELECT current_database()`).Scan(&actual); err != nil || actual != h.DBName {
		t.Fatal("connected database does not match dbtest ownership")
	}
}

func verifyDistinctOwnedDatabases(t *testing.T, source, target *dbtest.Harness) {
	t.Helper()
	if source == target || source.DBName == target.DBName {
		t.Fatal("restore source and destination are not distinct")
	}
	verifyConnectedDatabase(t, source)
	verifyConnectedDatabase(t, target)
}

func pgTools(t *testing.T) pgBinaries {
	t.Helper()
	bin := os.Getenv("KAPSORA_TEST_PG_BIN")
	if bin == "" && os.PathSeparator == '\\' {
		bin = `C:\Program Files\PostgreSQL\18\bin`
	}
	find := func(name string) string {
		candidate := name
		if bin != "" {
			candidate = filepath.Join(bin, name)
		}
		path, err := exec.LookPath(candidate)
		if err != nil {
			t.Skipf("preparation required: PostgreSQL 18 %s unavailable", name)
		}
		return path
	}
	return pgBinaries{dump: find("pg_dump"), restore: find("pg_restore")}
}

func runPG(t *testing.T, ctx context.Context, binary string, h *dbtest.Harness, args ...string) {
	t.Helper()
	verifyConnectedDatabase(t, h)
	rawURL := h.AdminURL
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "postgres" && u.Scheme != "postgresql" || u.User == nil {
		t.Fatal("invalid disposable database URL")
	}
	password, _ := u.User.Password()
	port := u.Port()
	if port == "" {
		port = "5432"
	}
	filtered := make([]string, 0, len(os.Environ())+5)
	for _, pair := range os.Environ() {
		name, _, _ := strings.Cut(pair, "=")
		if !strings.HasPrefix(strings.ToUpper(name), "PG") {
			filtered = append(filtered, pair)
		}
	}
	filtered = append(filtered, "PGHOST="+u.Hostname(), "PGPORT="+port,
		"PGUSER="+u.User.Username(), "PGPASSWORD="+password,
		"PGDATABASE="+strings.TrimPrefix(u.Path, "/"), "PGSSLMODE=disable")
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Env = filtered
	cmd.Stdin = nil
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	if err := cmd.Run(); err != nil {
		// Only this disposable fixture's diagnostics are involved. Strip the
		// credential before surfacing a bounded utility failure for repair.
		diagnostic := output.String()
		if password != "" {
			diagnostic = strings.ReplaceAll(diagnostic, password, "<redacted>")
		}
		if len(diagnostic) > 1200 {
			diagnostic = diagnostic[:1200]
		}
		t.Fatalf("owned PostgreSQL utility %s failed: %T: %s", filepath.Base(binary), err, diagnostic)
	}
}

func databaseName(t *testing.T, rawURL string) string {
	t.Helper()
	u, err := url.Parse(rawURL)
	if err != nil {
		t.Fatal("invalid disposable database URL")
	}
	return strings.TrimPrefix(u.Path, "/")
}

func clearOwnedDestination(t *testing.T, source, h *dbtest.Harness) {
	t.Helper()
	verifyDistinctOwnedDatabases(t, source, h)
	ctx, cancel := h.Ctx()
	defer cancel()
	rows, err := h.Admin.Query(ctx, `SELECT nspname FROM pg_namespace
		WHERE nspname NOT LIKE 'pg_%' AND nspname NOT IN ('information_schema','public')`)
	if err != nil {
		t.Fatal(err)
	}
	var schemas []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		schemas = append(schemas, name)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		t.Fatal(err)
	}
	rows.Close()
	for _, name := range schemas {
		quoted := `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
		if _, err := h.Admin.Exec(ctx, "DROP SCHEMA "+quoted+" CASCADE"); err != nil {
			t.Fatalf("reset disposable destination schema %s: %v", name, err)
		}
	}
}

func ownedDir(t *testing.T, root string, parts ...string) string {
	t.Helper()
	path := ownedPath(t, root, parts...)
	if err := os.MkdirAll(path, 0700); err != nil {
		t.Fatal(err)
	}
	return ownedPath(t, root, parts...)
}

func ownedPath(t *testing.T, root string, parts ...string) string {
	t.Helper()
	path, err := checkedOwnedPath(root, parts...)
	if err != nil {
		t.Fatal(err)
	}
	return path
}

// checkedOwnedPath refuses both lexical escape and existing link/reparse components.
// A missing suffix is allowed for a file about to be created, but every existing
// parent and the leaf (when present) are checked before an owned file operation.
func checkedOwnedPath(root string, parts ...string) (string, error) {
	path := filepath.Join(append([]string{root}, parts...)...)
	base, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(base, abs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", errors.New("recovery path escaped owned temporary directory")
	}
	current := base
	components := []string{"."}
	if rel != "." {
		components = append(components, strings.Split(rel, string(os.PathSeparator))...)
	}
	for _, component := range components {
		if component != "." {
			current = filepath.Join(current, component)
		}
		info, err := os.Lstat(current)
		if errors.Is(err, os.ErrNotExist) {
			break
		}
		if err != nil {
			return "", err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("recovery path contains link: %s", current)
		}
		resolved, err := filepath.EvalSymlinks(current)
		if err != nil {
			return "", err
		}
		if !samePath(resolved, current) {
			return "", fmt.Errorf("recovery path contains reparse point: %s", current)
		}
		followed, err := os.Stat(current)
		if err != nil || !os.SameFile(info, followed) {
			return "", fmt.Errorf("recovery path changes on follow: %s", current)
		}
	}
	return abs, nil
}

func samePath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if os.PathSeparator == '\\' {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func copyOwnedFile(t *testing.T, sourceHome, targetHome, bucket, key string) error {
	t.Helper()
	source := ownedPath(t, sourceHome, "storage", bucket, key)
	targetDir := ownedDir(t, targetHome, "storage", bucket)
	target := ownedPath(t, targetDir, key)
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	return errors.Join(copyErr, closeErr)
}

func fileHash(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

func restoredCipher(t *testing.T, h *dbtest.Harness, tenant, person uuid.UUID) []byte {
	t.Helper()
	ctx, cancel := h.Ctx()
	defer cancel()
	var cipher []byte
	if err := h.Admin.QueryRow(ctx, `SELECT identifier_cipher FROM party.person_identifier
		WHERE tenant_id=$1 AND person_id=$2 AND identifier_type='RECOVERY_ID'`, tenant, person).Scan(&cipher); err != nil {
		t.Fatal(err)
	}
	return cipher
}

func assertRestoredRows(t *testing.T, h *dbtest.Harness, tenant, person, canonical, alias, quarantine, link uuid.UUID, secureKey, quarantineKey string, secureDigest, encrypted []byte) {
	t.Helper()
	ctx, cancel := h.Ctx()
	defer cancel()
	var name, key, bucket, status string
	var digest []byte
	var duplicate *uuid.UUID
	if err := h.Admin.QueryRow(ctx, `SELECT first_name FROM party.person WHERE id=$1 AND tenant_id=$2`, person, tenant).Scan(&name); err != nil || name != "Synthetic" {
		t.Fatal("restored person mismatch")
	}
	if !bytes.Equal(restoredCipher(t, h, tenant, person), encrypted) {
		t.Fatal("encrypted field changed in restore")
	}
	for _, check := range []struct {
		id                              uuid.UUID
		wantKey, wantBucket, wantStatus string
		wantDuplicate                   *uuid.UUID
	}{
		{canonical, secureKey, "secure", "CLEAN", nil},
		{alias, secureKey, "secure", "CLEAN", &canonical},
		{quarantine, quarantineKey, "quarantine", "PENDING", nil},
	} {
		if err := h.Admin.QueryRow(ctx, `SELECT object_key,bucket,scan_status,sha256,duplicate_of_object_id
			FROM document.object WHERE id=$1 AND tenant_id=$2`, check.id, tenant).Scan(&key, &bucket, &status, &digest, &duplicate); err != nil {
			t.Fatal(err)
		}
		if key != check.wantKey || bucket != check.wantBucket || status != check.wantStatus ||
			(check.wantDuplicate == nil) != (duplicate == nil) ||
			(check.wantDuplicate != nil && *check.wantDuplicate != *duplicate) {
			t.Fatal("restored document object/alias mismatch")
		}
		if check.id != quarantine && !bytes.Equal(digest, secureDigest) {
			t.Fatal("restored document digest mismatch")
		}
	}
	var count int
	if err := h.Admin.QueryRow(ctx, `SELECT count(*) FROM document.version WHERE tenant_id=$1 AND object_id=$2 AND version_no=1`, tenant, canonical).Scan(&count); err != nil || count != 1 {
		t.Fatal("restored document version missing")
	}
	if err := h.Admin.QueryRow(ctx, `SELECT count(*) FROM document.link WHERE tenant_id=$1 AND id=$2 AND object_id=$3 AND aggregate_id=$4`, tenant, link, alias, person).Scan(&count); err != nil || count != 1 {
		t.Fatal("restored logical document link missing")
	}
	var exact string
	if err := h.Admin.QueryRow(ctx, `SELECT detail_json->>'exact_amount' FROM audit.event
		WHERE tenant_id=$1 AND resource_id=$2 AND action_code='recovery.synthetic.checkpoint'`, tenant, person).Scan(&exact); err != nil || exact != "12.340000" {
		t.Fatal("restored exact checkpoint amount mismatch")
	}
}

func matchesFile(t *testing.T, store *objectstore.Local, bucket, key string, want [32]byte) bool {
	t.Helper()
	r, err := store.Get(context.Background(), bucket, key)
	if err != nil {
		return false
	}
	defer func() { _ = r.Close() }()
	data, err := io.ReadAll(r)
	return err == nil && sha256.Sum256(data) == want
}

func assertFile(t *testing.T, store *objectstore.Local, bucket, key string, want [32]byte) {
	t.Helper()
	if !matchesFile(t, store, bucket, key, want) {
		t.Fatalf("restored %s object missing or hash mismatch", bucket)
	}
}

func assertSourceUnchanged(t *testing.T, source *dbtest.Harness, home string, tenant, person uuid.UUID, secureKey, quarantineKey string, secureDigest, quarantineDigest [32]byte, encrypted []byte) {
	t.Helper()
	if !bytes.Equal(restoredCipher(t, source, tenant, person), encrypted) {
		t.Fatal("source encrypted row changed")
	}
	if got := fileHash(t, filepath.Join(home, "storage", "secure", secureKey)); got != hex.EncodeToString(secureDigest[:]) {
		t.Fatal("source secure file changed")
	}
	if got := fileHash(t, filepath.Join(home, "storage", "quarantine", quarantineKey)); got != hex.EncodeToString(quarantineDigest[:]) {
		t.Fatal("source quarantine file changed")
	}
}

func TestCheckedOwnedPathRejectsEscape(t *testing.T) {
	root := t.TempDir()
	if _, err := checkedOwnedPath(root, "..", "outside"); err == nil {
		t.Fatal("lexical escape accepted")
	}
	if _, err := checkedOwnedPath(root, "new", "nested", "file"); err != nil {
		t.Fatalf("missing owned descendants rejected: %v", err)
	}
}

func TestCheckedOwnedPathRejectsExistingLinks(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	parentLink := filepath.Join(root, "linked-parent")
	if err := os.Symlink(outside, parentLink); err != nil {
		t.Skipf("local symlink creation unavailable: %T", err)
	}
	if _, err := checkedOwnedPath(root, "linked-parent", "new", "file"); err == nil {
		t.Fatal("existing linked parent with missing descendants accepted")
	}
	outsideFile := filepath.Join(outside, "file")
	if err := os.WriteFile(outsideFile, []byte("synthetic"), 0600); err != nil {
		t.Fatal(err)
	}
	leafLink := filepath.Join(root, "linked-leaf")
	if err := os.Symlink(outsideFile, leafLink); err != nil {
		t.Skipf("local file symlink creation unavailable: %T", err)
	}
	if _, err := checkedOwnedPath(root, "linked-leaf"); err == nil {
		t.Fatal("existing linked leaf accepted")
	}
}
