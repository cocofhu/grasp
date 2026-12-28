package projectchat

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"sync"
	"syscall"
)

// One cache per Runner, shared by its Chat supervisors. Only the local
// filesystem work is coalesced. Credentials and decisions are never shared.
type artifactCache struct {
	mu       sync.Mutex
	pending  map[string]chan struct{}
	dir      string
	identity os.FileInfo
}

func (c *artifactCache) acquire(ctx context.Context, key string) (release func(), waited bool) {
	for {
		c.mu.Lock()
		if c.pending == nil {
			c.pending = make(map[string]chan struct{})
		}
		done := c.pending[key]
		if done == nil {
			done = make(chan struct{})
			c.pending[key] = done
			c.mu.Unlock()
			return func() {
				c.mu.Lock()
				delete(c.pending, key)
				close(done)
				c.mu.Unlock()
			}, waited
		}
		c.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, true
		case <-done:
			waited = true
		}
	}
}

// Pin a directory descriptor for writes. If the visible directory has
// been replaced, start afresh without touching the replacement.
func (c *artifactCache) directory() (*os.Root, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !samePath(c.dir, c.identity) {
		dir, err := os.MkdirTemp("", "grasp-artifacts-")
		if err != nil {
			return nil, err
		}
		info, err := os.Lstat(dir)
		if err != nil || !info.IsDir() || !filepath.IsAbs(dir) {
			return nil, errConfig
		}
		c.dir, c.identity = dir, info
	}
	root, err := os.OpenRoot(c.dir)
	if err != nil {
		return nil, err
	}
	info, err := root.Stat(".")
	if err != nil || !os.SameFile(info, c.identity) {
		_ = root.Close()
		return nil, errConfig
	}
	return root, nil
}

func samePath(path string, want os.FileInfo) bool {
	if want == nil {
		return false
	}
	got, err := os.Lstat(path)
	return err == nil && os.SameFile(want, got)
}

func (c *artifactCache) obtain(ctx context.Context, m artifactManifest, allowed func() bool, fetch func(io.Writer) error) (string, error) {
	key := m.key()
	release, waited := c.acquire(ctx, key)
	if release == nil {
		return "", ctx.Err()
	}
	defer release()
	if ctx.Err() != nil || waited && !allowed() {
		return "", errConfig
	}
	root, err := c.directory()
	if err != nil {
		return "", err
	}
	defer func() { _ = root.Close() }()
	// Recheck a hit after hashing it. For a miss do the same after the
	// stream closes, before publishing anything under the shared key.
	if m.valid(root, key) {
		if !allowed() {
			return "", errConfig
		}
	} else {
		tmp := ".part-" + rand.Text()
		f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return "", err
		}
		defer func() { _ = root.Remove(tmp) }()
		err = fetch(f)
		if closeErr := f.Close(); err != nil || closeErr != nil || ctx.Err() != nil || !allowed() || !m.valid(root, tmp) {
			return "", errConfig
		}
		if err := root.Rename(tmp, key); err != nil {
			return "", err
		}
	}
	// Check the visible path again after the permission round trip or
	// rename. Neither an open descriptor nor a trusted name proves its bytes.
	if !m.valid(root, key) || ctx.Err() != nil {
		return "", errConfig
	}
	return filepath.Join(root.Name(), key), nil
}

func (m artifactManifest) valid(root *os.Root, name string) bool {
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != m.Size {
		return false
	}
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, m.Size+1))
	if err != nil || n != m.Size || hex.EncodeToString(h.Sum(nil)) != m.Digest {
		return false
	}
	after, err := f.Stat()
	if err != nil || after.Size() != info.Size() || !after.ModTime().Equal(info.ModTime()) {
		return false
	}
	dir, err := root.Stat(".")
	return err == nil && samePath(root.Name(), dir) && samePath(filepath.Join(root.Name(), name), info)
}
