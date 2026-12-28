// Package objectstore provides installation-scoped S3 storage for application files.
package objectstore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"path"
	"strings"
	"unicode"
)

// ErrTooLarge rejects an archive above the configured cap.
var ErrTooLarge = errors.New("object exceeds the configured size limit")

// ErrCreateUncertain means a conditional PUT lost its transport response.
// The caller must verify the original key before relying on its contents.
var ErrCreateUncertain = errors.New("conditional create outcome unknown")

// Object describes a stored archive.
type Object struct {
	Size   int64
	SHA256 string
}

// Store persists one archive per key. Put commits only after the reader ends
// cleanly: a failed or oversized stream leaves no object behind.
type Store interface {
	Put(ctx context.Context, key string, r io.Reader) (Object, error)
	Open(ctx context.Context, key string) (io.ReadCloser, error)
	Delete(ctx context.Context, key string) error
}

// Bucket lists keys relative to the same installation scope used by Store.
// The prefix denotes a directory, never a partial key.
type Bucket interface {
	Store
	List(context.Context, string) ([]string, error)
}

// ImmutableBucket only admits conditional creates. Published keys cannot be
// overwritten by a retry or another publisher.
type ImmutableBucket interface {
	Create(ctx context.Context, key string, value []byte) error
	Open(ctx context.Context, key string) (io.ReadCloser, error)
	Delete(ctx context.Context, key string) error
	List(context.Context, string) ([]string, error)
}

func validKey(key string) bool {
	if key == "" || path.IsAbs(key) || strings.Contains(key, "\\") || strings.IndexFunc(key, unicode.IsControl) >= 0 {
		return false
	}
	return path.Clean(key) == key && key != "." && key != ".." && !strings.HasPrefix(key, "../")
}

// meter counts and hashes the archive stream and enforces the size cap.
type meter struct {
	r    io.Reader
	max  int64
	n    int64
	hash hash.Hash
}

func newMeter(r io.Reader, max int64) *meter {
	return &meter{r: r, max: max, hash: sha256.New()}
}

func (m *meter) Read(p []byte) (int, error) {
	n, err := m.r.Read(p)
	m.n += int64(n)
	if m.max > 0 && m.n > m.max {
		return 0, ErrTooLarge
	}
	m.hash.Write(p[:n])
	return n, err
}

func (m *meter) object() Object {
	return Object{Size: m.n, SHA256: hex.EncodeToString(m.hash.Sum(nil))}
}

func keyError(key string) error {
	return fmt.Errorf("invalid object key %q", key)
}
