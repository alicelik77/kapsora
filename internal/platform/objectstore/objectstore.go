// Package objectstore keeps file bytes outside the database. S3 uses signed
// uploads; all secure reads stream through authenticated API routes. Both keep
// uploads quarantined until the worker records a clean scanner verdict.
//
// The interface is deliberately small and says nothing about S3. Everything above it
// speaks in buckets and keys, which is what makes the whole pipeline testable against an
// in-memory store and what would let a different object store be dropped in without
// touching a use case.
package objectstore

import (
	"context"
	"errors"
	"io"
	"time"
)

// ErrNotFound is returned when a key does not exist in the bucket. It is a value rather
// than a status code so callers do not have to know the transport underneath.
var ErrNotFound = errors.New("objectstore: object not found")

// StreamingStore is the storage-neutral byte interface. Put accepts an immutable
// upload, Get streams it, and Move promotes it without exposing its filesystem path.
// Local implements Move using a same-filesystem atomic rename.
type StreamingStore interface {
	Put(context.Context, string, string, io.Reader, int64) error
	Get(context.Context, string, string) (io.ReadCloser, error)
	Move(context.Context, string, string, string, string) error
	Delete(context.Context, string, string) error
	Exists(context.Context, string, string) (bool, error)
}

// PresignedURL describes a transfer target. Upload targets may be store-signed
// bearer URLs; download targets are authenticated logical-document API routes.
type PresignedURL struct {
	URL       string
	Method    string
	ExpiresAt time.Time
	// Headers are the request headers the client must send exactly as given. They are
	// part of the signature, so a client that sends a different content length or media
	// type is refused by the object store rather than by a check the API would have had
	// to make on bytes it never sees.
	Headers map[string]string
}

// PutConstraint is what an upload URL is allowed to write. Both fields are signed into
// the URL: this is where the size limit of an upload actually lives, because the API has
// no body to measure (WP-I4-04 section 2.3).
type PutConstraint struct {
	ContentType string
	ByteSize    int64
	TTL         time.Duration
}

// Store is the object storage port.
type Store interface {
	// PresignPut returns a URL that writes exactly one object of the declared size and
	// media type.
	PresignPut(ctx context.Context, bucket, key string, c PutConstraint) (PresignedURL, error)
	// PresignGet returns a URL that reads one object for ttl.
	PresignGet(ctx context.Context, bucket, key string, ttl time.Duration) (PresignedURL, error)
	// Open streams an object for worker scanning and authenticated byte delivery.
	Open(ctx context.Context, bucket, key string) (io.ReadCloser, error)
	// Write stores bytes the platform itself produced. It is the one way into this store
	// that does not go through a client's presigned URL, and it exists for exactly one kind
	// of file: the ones nobody uploaded. WP-I7-05's exports are rendered by the worker, so
	// there is no browser to hand a URL to and no untrusted bytes to quarantine — the
	// process that wrote them is the process that stores them.
	//
	// It is deliberately not a way to accept an upload. Nothing in the API layer may call
	// it, because the API never holds a file body (v1.2 39.14).
	Write(ctx context.Context, bucket, key string, body []byte, contentType string) error
	// Copy is a server-side copy: the promotion from quarantine to secure never pulls the
	// bytes through this process.
	Copy(ctx context.Context, srcBucket, srcKey, dstBucket, dstKey string) error
	// Remove deletes an object. Deleting a key that is already gone succeeds, so the
	// worker can be redelivered the same scan without the second run failing.
	Remove(ctx context.Context, bucket, key string) error
	// Exists reports whether a key is present. It is what the infected-file test asks the
	// secure bucket, and what the promotion asks before it deletes the quarantine copy.
	Exists(ctx context.Context, bucket, key string) (bool, error)
}
