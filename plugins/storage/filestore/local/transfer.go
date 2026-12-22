//go:build linux || darwin || freebsd

package local

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"

	"github.com/cocofhu/grasp/plugins/storage/filestore/api"
	"github.com/cocofhu/grasp/plugins/storage/filestore/internal/readctx"
)

// Never share a transfer inode with another attempt or a durable object,
// including when the bytes are identical. Only the sender takes an exclusive
// lock. Observers and the reaper use shared probes, so a probe cannot be
// mistaken for a live sender.
func (s *store) transferPath(ref string) string {
	return filepath.Join(s.root, "transfers", fmt.Sprintf("%x", sha256.Sum256([]byte(ref))))
}

func (s *store) StageTransfer(ctx context.Context, data []byte) (string, func(), error) {
	if err := ctx.Err(); err != nil {
		return "", nil, err
	}
	f, ref, err := s.createTransfer(ctx, sha256.Sum256(data))
	if err != nil {
		return "", nil, err
	}
	release := sync.OnceFunc(func() {
		_ = os.Remove(f.Name())
		_ = f.Close()
	})
	if _, err = f.Write(data); err == nil {
		err = ctx.Err()
	}
	if err != nil {
		release()
		return "", nil, err
	}
	return ref, release, nil
}

func (s *store) createTransfer(ctx context.Context, digest [sha256.Size]byte) (*os.File, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, "", api.ErrClosed
	}
	if err := os.MkdirAll(filepath.Join(s.root, "transfers"), 0700); err != nil {
		return nil, "", err
	}
	for ctx.Err() == nil {
		ref := fmt.Sprintf("%s.%x", rand.Text(), digest)
		path := s.transferPath(ref)
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
		if err != nil {
			return nil, "", err
		}
		current, err := lockMarker(f, path, syscall.LOCK_EX)
		if current {
			return f, ref, nil
		}
		_ = f.Close()
		if err != nil {
			_ = os.Remove(path)
			return nil, "", err
		}
		// A recovery sweep won the race to lock the new file. Use a fresh
		// name so any in-flight probes of that inode cannot unlink its successor.
	}
	return nil, "", ctx.Err()
}

func (s *store) ReadTransfer(ctx context.Context, ref string) ([]byte, error) {
	// An open descriptor pins the data through a concurrent sender timeout.
	// The owner must still check TransferActive after reserving the request.
	f, err := os.Open(s.transferPath(ref))
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(readctx.Wrap(ctx, f))
	if err != nil {
		return nil, err
	}
	_, digest, _ := strings.Cut(ref, ".")
	if fmt.Sprintf("%x", sha256.Sum256(data)) != digest {
		return nil, errors.New("queue transfer checksum mismatch")
	}
	return data, nil
}

func (s *store) TransferActive(ref string) (bool, error) {
	abandoned, err := probeClaim(s.transferPath(ref), false)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return !abandoned && err == nil, err
}

// SweepTransfers runs during startup and periodic queue recovery. Process
// exit drops the sender lock, so there is no clock skew or age threshold.
func (s *store) SweepTransfers() error {
	dir := filepath.Join(s.root, "transfers")
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var sweepErr error
	for _, e := range entries {
		digest, err := hex.DecodeString(e.Name())
		if err != nil || len(digest) != sha256.Size || !e.Type().IsRegular() {
			continue
		}
		if _, err = probeClaim(filepath.Join(dir, e.Name()), true); err != nil && !errors.Is(err, os.ErrNotExist) {
			sweepErr = errors.Join(sweepErr, err)
		}
	}
	return sweepErr
}
