package objectstore

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var (
	ErrInvalidKey    = errors.New("objectstore: invalid object ID")
	ErrCapacity      = errors.New("objectstore: insufficient storage capacity")
	ErrAlreadyExists = errors.New("objectstore: object already exists")
)

const defaultMaxUploadBytes int64 = 50 << 20
const defaultBudgetBytes int64 = 10 << 30

// LocalOptions describes private storage beneath the panel's writable HOME.
// BudgetBytes limits this store's bytes. The free-space check also protects the
// underlying filesystem; it does not measure the hosting account's shared quota.
type LocalOptions struct {
	Home           string
	MaxUploadBytes int64
	BudgetBytes    int64
}

// Local stores opaque IDs in private quarantine and secure directories.
type Local struct {
	root      *os.Root
	state     *localState
	stateKey  string
	maxUpload int64
	budget    int64
	closeOnce sync.Once
	closeErr  error
}

type localState struct {
	mu   sync.Mutex
	used int64
	refs int
}

var localStates = struct {
	sync.Mutex
	byPath map[string]*localState
}{byPath: make(map[string]*localState)}

func NewRandomID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw[:]), nil
}

func validID(key string) bool {
	if len(key) != 32 {
		return false
	}
	for _, c := range key {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func localName(bucket, key string) (string, error) {
	if bucket != "quarantine" && bucket != "secure" {
		return "", fmt.Errorf("objectstore: invalid bucket %q", bucket)
	}
	if !validID(key) {
		return "", ErrInvalidKey
	}
	return bucket + "/" + key, nil
}

func NewLocal(o LocalOptions) (*Local, error) {
	if o.Home == "" {
		return nil, errors.New("objectstore: HOME is required")
	}
	if o.MaxUploadBytes <= 0 {
		o.MaxUploadBytes = defaultMaxUploadBytes
	}
	if o.BudgetBytes <= 0 {
		o.BudgetBytes = defaultBudgetBytes
	}
	storage, err := filepath.Abs(filepath.Join(o.Home, "storage"))
	if err != nil {
		return nil, err
	}
	for _, dir := range []string{storage, filepath.Join(storage, "quarantine"), filepath.Join(storage, "secure")} {
		if err := os.Mkdir(dir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		info, err := os.Lstat(dir)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("objectstore: unsafe directory %s", dir)
		}
		// Directories need owner execute permission for traversal; no group/world access.
		if err := os.Chmod(dir, 0700); err != nil { // #nosec G302 -- owner-only directory, verified above
			return nil, err
		}
	}
	root, err := os.OpenRoot(storage)
	if err != nil {
		return nil, err
	}
	localStates.Lock()
	defer localStates.Unlock()
	if state := localStates.byPath[storage]; state != nil {
		state.refs++
		return &Local{root: root, state: state, stateKey: storage, maxUpload: o.MaxUploadBytes, budget: o.BudgetBytes}, nil
	}
	state := &localState{refs: 1}
	for _, bucket := range []string{"quarantine", "secure"} {
		entries, err := os.ReadDir(filepath.Join(storage, bucket))
		if err != nil {
			return nil, errors.Join(err, root.Close())
		}
		for _, entry := range entries {
			isTemp := strings.HasPrefix(entry.Name(), ".upload-") && validID(strings.TrimPrefix(entry.Name(), ".upload-"))
			if (!validID(entry.Name()) && !isTemp) || !entry.Type().IsRegular() {
				return nil, errors.Join(fmt.Errorf("objectstore: unsafe entry %s/%s", bucket, entry.Name()), root.Close())
			}
			info, err := entry.Info()
			if err != nil {
				return nil, errors.Join(err, root.Close())
			}
			state.used += info.Size()
		}
	}
	localStates.byPath[storage] = state
	return &Local{root: root, state: state, stateKey: storage, maxUpload: o.MaxUploadBytes, budget: o.BudgetBytes}, nil
}

func (l *Local) Close() error {
	l.closeOnce.Do(func() {
		localStates.Lock()
		defer localStates.Unlock()
		if state := localStates.byPath[l.stateKey]; state == l.state {
			state.refs--
			if state.refs == 0 {
				delete(localStates.byPath, l.stateKey)
			}
		}
		l.closeErr = l.root.Close()
	})
	return l.closeErr
}

func (l *Local) checkBucket(bucket string) error {
	info, err := l.root.Lstat(bucket)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("objectstore: unsafe bucket directory %s", bucket)
	}
	return nil
}

var _ Store = (*Local)(nil)
var _ StreamingStore = (*Local)(nil)

func (l *Local) PresignPut(context.Context, string, string, PutConstraint) (PresignedURL, error) {
	return PresignedURL{}, errors.New("objectstore: local storage requires authenticated application upload")
}
func (l *Local) PresignGet(context.Context, string, string, time.Duration) (PresignedURL, error) {
	return PresignedURL{}, errors.New("objectstore: local storage requires authenticated application download")
}

// Write is for files generated by the application, never for client uploads.
func (l *Local) Write(ctx context.Context, bucket, key string, body []byte, _ string) error {
	return l.put(ctx, bucket, key, bytes.NewReader(body), int64(len(body)), true)
}
func (l *Local) Copy(ctx context.Context, srcBucket, srcKey, dstBucket, dstKey string) error {
	return l.Move(ctx, srcBucket, srcKey, dstBucket, dstKey)
}

// Put accepts exactly size bytes and publishes only after a durable temp write.
// The mutex serializes capacity reservations and destination checks in this process.
func (l *Local) Put(ctx context.Context, bucket, key string, body io.Reader, size int64) error {
	return l.put(ctx, bucket, key, body, size, false)
}

func (l *Local) put(ctx context.Context, bucket, key string, body io.Reader, size int64, generated bool) error {
	name, err := localName(bucket, key)
	if err != nil {
		return err
	}
	if !generated && bucket != "quarantine" {
		return errors.New("objectstore: uploads must enter quarantine")
	}
	if size < 0 || size > l.maxUpload {
		return ErrCapacity
	}
	l.state.mu.Lock()
	defer l.state.mu.Unlock()
	if err := l.checkBucket(bucket); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if ok, err := l.existsLocked(name); err != nil {
		return err
	} else if ok {
		return ErrAlreadyExists
	}
	if size > l.budget-l.state.used {
		return ErrCapacity
	}
	free, err := availableBytes(l.root.Name())
	if err != nil {
		return err
	}
	if size > free {
		return ErrCapacity
	}
	tmpID, err := NewRandomID()
	if err != nil {
		return err
	}
	tmp := bucket + "/.upload-" + tmpID
	f, err := l.root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	committed := false
	defer func() {
		_ = f.Close()
		if !committed {
			_ = l.root.Remove(tmp)
		}
	}()
	buf := make([]byte, 64<<10)
	var written int64
	for written < size {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, readErr := body.Read(buf[:min(int64(len(buf)), size-written)])
		if n > 0 {
			if _, err := f.Write(buf[:n]); err != nil {
				return err
			}
			written += int64(n)
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) && written < size {
				return io.ErrUnexpectedEOF
			}
			if !errors.Is(readErr, io.EOF) {
				return readErr
			}
		}
		if n == 0 {
			return io.ErrNoProgress
		}
	}
	var extra [1]byte
	if n, err := body.Read(extra[:]); n != 0 {
		return errors.New("objectstore: body exceeds declared size")
	} else if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := l.root.Rename(tmp, name); err != nil {
		return err
	}
	committed = true
	l.state.used += written
	return syncDirectory(filepath.Join(l.root.Name(), bucket))
}

func (l *Local) existsLocked(name string) (bool, error) {
	info, err := l.root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() {
		return false, errors.New("objectstore: unsafe object type")
	}
	return true, nil
}

func (l *Local) Get(ctx context.Context, bucket, key string) (io.ReadCloser, error) {
	return l.Open(ctx, bucket, key)
}
func (l *Local) Open(ctx context.Context, bucket, key string) (io.ReadCloser, error) {
	name, err := localName(bucket, key)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	l.state.mu.Lock()
	defer l.state.mu.Unlock()
	if err := l.checkBucket(bucket); err != nil {
		return nil, err
	}
	ok, err := l.existsLocked(name)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrNotFound
	}
	return l.root.Open(name)
}

func (l *Local) Move(ctx context.Context, srcBucket, srcKey, dstBucket, dstKey string) error {
	if srcBucket != "quarantine" || dstBucket != "secure" {
		return errors.New("objectstore: only quarantine to secure move is allowed")
	}
	return l.move(ctx, srcBucket, srcKey, dstBucket, dstKey)
}

// Recover reverses a promotion after a crash left the database record pending.
// The caller must scan the returned quarantine file again before serving it.
func (l *Local) Recover(ctx context.Context, key string) error {
	return l.move(ctx, "secure", key, "quarantine", key)
}

func (l *Local) move(ctx context.Context, srcBucket, srcKey, dstBucket, dstKey string) error {
	src, err := localName(srcBucket, srcKey)
	if err != nil {
		return err
	}
	dst, err := localName(dstBucket, dstKey)
	if err != nil {
		return err
	}
	l.state.mu.Lock()
	defer l.state.mu.Unlock()
	if err := l.checkBucket(srcBucket); err != nil {
		return err
	}
	if err := l.checkBucket(dstBucket); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if ok, err := l.existsLocked(src); err != nil {
		return err
	} else if !ok {
		return ErrNotFound
	}
	if ok, err := l.existsLocked(dst); err != nil {
		return err
	} else if ok {
		return ErrAlreadyExists
	}
	if err := l.root.Rename(src, dst); err != nil {
		return err
	}
	if err := syncDirectory(filepath.Join(l.root.Name(), srcBucket)); err != nil {
		return err
	}
	return syncDirectory(filepath.Join(l.root.Name(), dstBucket))
}

func (l *Local) Delete(ctx context.Context, bucket, key string) error {
	return l.Remove(ctx, bucket, key)
}
func (l *Local) Remove(ctx context.Context, bucket, key string) error {
	name, err := localName(bucket, key)
	if err != nil {
		return err
	}
	l.state.mu.Lock()
	defer l.state.mu.Unlock()
	if err := l.checkBucket(bucket); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	info, err := l.root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("objectstore: unsafe object type")
	}
	if err := l.root.Remove(name); err != nil {
		return err
	}
	l.state.used -= info.Size()
	return syncDirectory(filepath.Join(l.root.Name(), bucket))
}
func (l *Local) Exists(ctx context.Context, bucket, key string) (bool, error) {
	name, err := localName(bucket, key)
	if err != nil {
		return false, err
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	l.state.mu.Lock()
	defer l.state.mu.Unlock()
	if err := l.checkBucket(bucket); err != nil {
		return false, err
	}
	return l.existsLocked(name)
}
