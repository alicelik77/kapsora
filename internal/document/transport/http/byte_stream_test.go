package documenthttp

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"
)

type brokenReader struct{ err error }

func (b brokenReader) Read([]byte) (int, error) { return 0, b.err }

type brokenWriter struct{ err error }

func (b brokenWriter) Write([]byte) (int, error) { return 0, b.err }

type cancelReader struct{ ctx context.Context }

func (c cancelReader) Read([]byte) (int, error) { return 0, c.ctx.Err() }

type emptyThenByte struct{ empty bool }

func (r *emptyThenByte) Read(p []byte) (int, error) {
	if !r.empty {
		r.empty = true
		return 0, nil
	}
	p[0] = '!'
	return 1, nil
}

func TestCopyDocumentBytesVerifiesCompleteStream(t *testing.T) {
	content := []byte("synthetic secure bytes")
	var out bytes.Buffer
	if err := copyDocumentBytes(&out, bytes.NewReader(content), int64(len(content))); err != nil || !bytes.Equal(out.Bytes(), content) {
		t.Fatalf("exact stream: %v", err)
	}
	if err := copyDocumentBytes(io.Discard, bytes.NewReader(content[:4]), int64(len(content))); !errors.Is(err, io.EOF) {
		t.Fatalf("short stream: %v", err)
	}
	if err := copyDocumentBytes(io.Discard, bytes.NewReader(append(bytes.Clone(content), '!')), int64(len(content))); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("overlong stream: %v", err)
	}
	if err := copyDocumentBytes(io.Discard, io.MultiReader(bytes.NewReader(content), &emptyThenByte{}), int64(len(content))); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("overlong stream after empty read: %v", err)
	}
	upstream := errors.New("upstream read failed")
	if err := copyDocumentBytes(io.Discard, brokenReader{upstream}, int64(len(content))); !errors.Is(err, upstream) {
		t.Fatalf("read failure: %v", err)
	}
	downstream := errors.New("client disconnected")
	if err := copyDocumentBytes(brokenWriter{downstream}, bytes.NewReader(content), int64(len(content))); !errors.Is(err, downstream) {
		t.Fatalf("write failure: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := copyDocumentBytes(io.Discard, cancelReader{ctx}, int64(len(content))); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled stream: %v", err)
	}
}
