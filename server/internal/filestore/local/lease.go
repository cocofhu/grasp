//go:build linux || darwin || freebsd

package local

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"syscall"
)

// Claim files are separate from immutable objects. Publishing identical bytes
// can replace a payload inode and would silently bypass a lock on that inode.
func (s *store) claimPath(key string) string {
	return filepath.Join(s.root, "claims", fmt.Sprintf("%x", sha256.Sum256([]byte(key))))
}

// HoldClaim keeps a unique owner's marker locked until release or process
// exit. The caller must use a fresh key for every change of ownership.
func (s *store) HoldClaim(key string) (func(retire bool), error) {
	path := s.claimPath(key)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		return nil, err
	}
	var once sync.Once
	return func(retire bool) {
		once.Do(func() {
			if retire {
				_ = os.Remove(path)
			}
			_ = f.Close()
		})
	}, nil
}

// ClaimAbandoned is affirmative only for a marker whose holder exited.
// Legacy workers and a clean release leave no such evidence.
func (s *store) ClaimAbandoned(key string) (bool, error) {
	f, err := os.Open(s.claimPath(key))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer func() { _ = f.Close() }()
	err = syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return false, nil
	}
	return err == nil, err
}
