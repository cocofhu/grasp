//go:build linux || darwin || freebsd

package local

import (
	"crypto/sha256"
	"encoding/hex"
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
// A missing marker returns os.ErrNotExist, distinct from a held lock.
func (s *store) ClaimAbandoned(key string) (bool, error) {
	return probeClaim(s.claimPath(key), false)
}

// Keep the probe lock through unlink so a racing creator cannot finish
// locking and publish a reference between our check and removal.
func probeClaim(path string, retire bool) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer func() { _ = f.Close() }()
	err = syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return false, nil
	}
	if err == nil && retire {
		err = os.Remove(path)
	}
	return err == nil, err
}

// HoldPreparation shares a marker among concurrent attempts for the same
// request. The receipt transaction chooses the winner. A process exit drops
// that attempt's lock even if it never ran its release function.
func (s *store) HoldPreparation(key string) (func(), error) {
	path := s.preparationPath(key)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	for {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
		if err != nil {
			return nil, err
		}
		current, err := lockMarker(f, path, syscall.LOCK_SH)
		if err != nil || !current {
			_ = f.Close()
			if err != nil {
				return nil, err
			}
			continue
		}
		return sync.OnceFunc(func() {
			// Only the last holder may remove the shared marker.
			_, _ = retirePreparation(f, path)
			_ = f.Close()
		}), nil
	}
}

func lockMarker(f *os.File, path string, mode int) (bool, error) {
	if err := syscall.Flock(int(f.Fd()), mode); err != nil {
		return false, err
	}
	// A peer could have retired the inode between open and lock.
	return currentMarker(f, path)
}

func currentMarker(f *os.File, path string) (bool, error) {
	opened, err := f.Stat()
	if err != nil {
		return false, err
	}
	current, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil && os.SameFile(opened, current), err
}

func retirePreparation(f *os.File, path string) (busy bool, err error) {
	err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	if current, err := currentMarker(f, path); err != nil || !current {
		// The path may already belong to a new attempt. A stale probe
		// must never report absence or remove its successor's marker.
		return true, err
	}
	return false, os.Remove(path)
}

// Preparing also cleans up unlocked markers left by a crashed submitter.
func (s *store) Preparing(key string) (bool, error) {
	return probePreparation(s.preparationPath(key))
}

func probePreparation(path string) (bool, error) {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer func() { _ = f.Close() }()
	return retirePreparation(f, path)
}

func (s *store) preparationPath(key string) string {
	dir := filepath.Join(s.root, "preparations")
	// Reap markers left by crashes even for requests never queried again.
	// The same exclusive probe protects attempts active on another server.
	s.preparationSweep.Do(func() {
		entries, _ := os.ReadDir(dir)
		for _, entry := range entries {
			name := entry.Name()
			if digest, err := hex.DecodeString(name); err == nil && len(digest) == sha256.Size && entry.Type().IsRegular() {
				_, _ = probePreparation(filepath.Join(dir, name))
			}
		}
	})
	return filepath.Join(dir, fmt.Sprintf("%x", sha256.Sum256([]byte(key))))
}
