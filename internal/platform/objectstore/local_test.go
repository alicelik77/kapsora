package objectstore

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type finalEOFReader struct{ data []byte }

func (r *finalEOFReader) Read(p []byte) (int, error) {
	if len(r.data) == 0 {
		return 0, io.EOF
	}
	n := copy(p, r.data)
	r.data = r.data[n:]
	return n, io.EOF
}

func TestLocalLifecycleAndGuards(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	l, err := NewLocal(LocalOptions{Home: home, MaxUploadBytes: 8, BudgetBytes: 8})
	if err != nil {
		t.Fatal(err)
	}
	defer closeLocalTest(t, l)
	id, err := NewRandomID()
	if err != nil {
		t.Fatal(err)
	}
	if len(id) != 32 {
		t.Fatal(id)
	}
	for _, bad := range []string{"../" + id, "a/" + id, strings.ToUpper(id), "..", id + "/x"} {
		if err := l.Put(ctx, "quarantine", bad, bytes.NewReader(nil), 0); !errors.Is(err, ErrInvalidKey) {
			t.Fatalf("%q: %v", bad, err)
		}
	}
	if err := l.Put(ctx, "quarantine", id, bytes.NewReader([]byte("partial")), 8); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(filepath.Join(home, "storage", "quarantine")); err != nil || len(entries) != 0 {
		t.Fatalf("partial upload left entries %v, %v", entries, err)
	}
	if err := l.Put(ctx, "quarantine", id, bytes.NewReader([]byte("infected?")), 9); !errors.Is(err, ErrCapacity) {
		t.Fatal(err)
	}
	if err := l.Put(ctx, "quarantine", id, bytes.NewReader([]byte("safe")), 4); err != nil {
		t.Fatal(err)
	}
	if err := l.Put(ctx, "quarantine", id, bytes.NewReader([]byte("edit")), 4); !errors.Is(err, ErrAlreadyExists) {
		t.Fatal(err)
	}
	if err := l.Move(ctx, "quarantine", id, "secure", id); err != nil {
		t.Fatal(err)
	}
	if ok, _ := l.Exists(ctx, "quarantine", id); ok {
		t.Fatal("quarantine remains")
	}
	r, err := l.Get(ctx, "secure", id)
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(r)
	closeLocalTest(t, r)
	if err != nil || string(got) != "safe" {
		t.Fatalf("%q %v", got, err)
	}
	if err := l.Delete(ctx, "secure", id); err != nil {
		t.Fatal(err)
	}
	if ok, _ := l.Exists(ctx, "secure", id); ok {
		t.Fatal("delete failed")
	}
}

func TestLocalSharedCapacityAndRecovery(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	a, err := NewLocal(LocalOptions{Home: home, BudgetBytes: 8})
	if err != nil {
		t.Fatal(err)
	}
	defer closeLocalTest(t, a)
	b, err := NewLocal(LocalOptions{Home: home, BudgetBytes: 8})
	if err != nil {
		t.Fatal(err)
	}
	defer closeLocalTest(t, b)
	id1, _ := NewRandomID()
	id2, _ := NewRandomID()
	if err := a.Put(ctx, "quarantine", id1, &finalEOFReader{data: []byte("12345678")}, 8); err != nil {
		t.Fatalf("final read returned bytes and EOF: %v", err)
	}
	if err := b.Put(ctx, "quarantine", id2, bytes.NewReader([]byte("x")), 1); !errors.Is(err, ErrCapacity) {
		t.Fatalf("second instance exceeded budget: %v", err)
	}
	if err := b.Move(ctx, "quarantine", id1, "secure", id1); err != nil {
		t.Fatal(err)
	}
	if err := a.Recover(ctx, id1); err != nil {
		t.Fatal(err)
	}
	if present, err := b.Exists(ctx, "quarantine", id1); err != nil || !present {
		t.Fatalf("recovered object missing: present=%v err=%v", present, err)
	}
	if err := a.Recover(ctx, id1); !errors.Is(err, ErrAlreadyExists) && !errors.Is(err, ErrNotFound) {
		t.Fatalf("repeated recovery: %v", err)
	}
}

func TestNewLocalLeavesUploadTempFilesIntact(t *testing.T) {
	home := t.TempDir()
	a, err := NewLocal(LocalOptions{Home: home})
	if err != nil {
		t.Fatal(err)
	}
	defer closeLocalTest(t, a)
	temp := filepath.Join(home, "storage", "quarantine", ".upload-0123456789abcdef0123456789abcdef")
	if err := os.WriteFile(temp, []byte("in progress"), 0600); err != nil {
		t.Fatal(err)
	}
	b, err := NewLocal(LocalOptions{Home: home})
	if err != nil {
		t.Fatal(err)
	}
	defer closeLocalTest(t, b)
	if _, err := os.Stat(temp); err != nil {
		t.Fatalf("second initialization removed an upload temp file: %v", err)
	}
}

func TestLocalCloseTwiceKeepsOtherInstanceState(t *testing.T) {
	home := t.TempDir()
	a, err := NewLocal(LocalOptions{Home: home, BudgetBytes: 1})
	if err != nil {
		t.Fatal(err)
	}
	b, err := NewLocal(LocalOptions{Home: home, BudgetBytes: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer closeLocalTest(t, b)
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	c, err := NewLocal(LocalOptions{Home: home, BudgetBytes: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer closeLocalTest(t, c)
	id1, _ := NewRandomID()
	id2, _ := NewRandomID()
	if err := b.Put(context.Background(), "quarantine", id1, bytes.NewReader([]byte("x")), 1); err != nil {
		t.Fatal(err)
	}
	if err := c.Put(context.Background(), "quarantine", id2, bytes.NewReader([]byte("y")), 1); !errors.Is(err, ErrCapacity) {
		t.Fatalf("capacity diverged after double close: %v", err)
	}
}

func TestNewLocalCountsSecureTempAndRejectsSwappedBucket(t *testing.T) {
	home := t.TempDir()
	a, err := NewLocal(LocalOptions{Home: home, BudgetBytes: 2})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	secure := filepath.Join(home, "storage", "secure")
	temp := filepath.Join(secure, ".upload-0123456789abcdef0123456789abcdef")
	if err := os.WriteFile(temp, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	b, err := NewLocal(LocalOptions{Home: home, BudgetBytes: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer closeLocalTest(t, b)
	id, _ := NewRandomID()
	if err := b.Put(context.Background(), "quarantine", id, bytes.NewReader([]byte("yy")), 2); !errors.Is(err, ErrCapacity) {
		t.Fatalf("secure temp not counted: %v", err)
	}
	if err := os.Rename(secure, secure+"-old"); err != nil {
		t.Skipf("cannot swap open bucket directory: %v", err)
	}
	if err := os.Symlink(secure+"-old", secure); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := b.Exists(context.Background(), "secure", id); err == nil {
		t.Fatal("accepted swapped bucket symlink")
	}
}

func TestLocalSymlinkRejected(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	l, err := NewLocal(LocalOptions{Home: home})
	if err != nil {
		t.Fatal(err)
	}
	defer closeLocalTest(t, l)
	id, err := NewRandomID()
	if err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(outside, []byte("secret"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(home, "storage", "secure", id)); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := l.Get(ctx, "secure", id); err == nil {
		t.Fatal("followed symlink")
	}
	if err := l.Delete(ctx, "secure", id); err == nil {
		t.Fatal("deleted symlink")
	}
}

func closeLocalTest(t *testing.T, closer io.Closer) {
	t.Helper()
	if err := closer.Close(); err != nil {
		t.Errorf("close: %v", err)
	}
}
