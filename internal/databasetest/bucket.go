package databasetest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/cocofhu/grasp/plugins/storage/objectstore"
)

// TestBucket keeps archives under one directory on the server host.
type TestBucket struct {
	root string
	max  int64
}

// NewBucket creates root when missing.
func NewBucket(root string, max int64) (*TestBucket, error) {
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, err
	}
	return &TestBucket{root: root, max: max}, nil
}

func (l *TestBucket) file(key string) (string, error) {
	if !fs.ValidPath(key) || key == "." {
		return "", os.ErrInvalid
	}
	return filepath.Join(l.root, filepath.FromSlash(key)), nil
}

func (l *TestBucket) Put(ctx context.Context, key string, r io.Reader) (objectstore.Object, error) {
	dst, err := l.file(key)
	if err != nil {
		return objectstore.Object{}, err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return objectstore.Object{}, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".partial-*")
	if err != nil {
		return objectstore.Object{}, err
	}
	committed := false
	defer func() {
		if !committed {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()
	h := sha256.New()
	if l.max > 0 {
		r = io.LimitReader(r, l.max+1)
	}
	n, err := io.Copy(io.MultiWriter(tmp, h), contextReader{ctx: ctx, r: r})
	if l.max > 0 && n > l.max {
		return objectstore.Object{}, objectstore.ErrTooLarge
	}
	if err != nil {
		return objectstore.Object{}, err
	}
	if err := tmp.Sync(); err != nil {
		return objectstore.Object{}, err
	}
	if err := tmp.Close(); err != nil {
		return objectstore.Object{}, err
	}
	if err := os.Rename(tmp.Name(), dst); err != nil {
		return objectstore.Object{}, err
	}
	committed = true
	return objectstore.Object{Size: n, SHA256: hex.EncodeToString(h.Sum(nil))}, nil
}

func (l *TestBucket) Open(_ context.Context, key string) (io.ReadCloser, error) {
	f, err := l.file(key)
	if err != nil {
		return nil, err
	}
	return os.Open(f)
}

func (l *TestBucket) Delete(_ context.Context, key string) error {
	f, err := l.file(key)
	if err != nil {
		return err
	}
	if err := os.Remove(f); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if dir := filepath.Dir(f); dir != filepath.Clean(l.root) {
		_ = os.Remove(dir) // drop the per-session directory once empty
	}
	return nil
}

// contextReader stops a local copy when the request is cancelled.
type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (c contextReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

func Bucket(root string) *TestBucket {
	b, err := NewBucket(root, 0)
	if err != nil {
		panic(err)
	}
	return b
}

func (l *TestBucket) List(ctx context.Context, dir string) ([]string, error) {
	root, err := l.file(dir)
	if err != nil {
		return nil, err
	}
	var keys []string
	err = filepath.WalkDir(root, func(name string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if !d.IsDir() {
			key, err := filepath.Rel(l.root, name)
			if err != nil {
				return err
			}
			keys = append(keys, filepath.ToSlash(key))
		}
		return ctx.Err()
	})
	return keys, err
}
