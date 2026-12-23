package blob

import (
	"context"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/rs/zerolog/log"
)

const cleanupDelay = 5 * time.Minute

// StartCleanup retains failed upload IDs on the tenant volume. Only IDs
// generated for unpublished attachments enter this journal. The returned
// stop function cancels in-flight requests and waits for the worker.
func (store *Objects) StartCleanup(dir string) func() {
	store.cleanupDir = dir
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(cleanupDelay)
		defer tick.Stop()
		for {
			store.retryCleanup(ctx, time.Now())
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}

// A failed PUT can still complete after the immediate DELETE. Keep the
// marker for a delayed second pass even if the first cleanup succeeds.
func (s *Objects) discardUpload(ctx context.Context, id string) error {
	var journalErr error
	if s.cleanupDir != "" {
		journalErr = os.MkdirAll(s.cleanupDir, 0700)
		if journalErr == nil {
			journalErr = os.WriteFile(filepath.Join(s.cleanupDir, id), nil, 0600)
		}
	}
	return errors.Join(journalErr, s.deleteUpload(context.WithoutCancel(ctx), id))
}

func (s *Objects) deleteUpload(ctx context.Context, id string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	key := attachmentKey(id)
	return errors.Join(s.objects.Delete(ctx, key+"meta.json"), s.objects.Delete(ctx, key+"blob"))
}

func (s *Objects) retryCleanup(ctx context.Context, now time.Time) {
	entries, err := os.ReadDir(s.cleanupDir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Warn().Err(err).Msg("storage: read attachment cleanup journal")
	}
	for _, entry := range entries {
		if ctx.Err() != nil {
			return
		}
		id := entry.Name()
		if _, err := hex.DecodeString(id); len(id) != 32 || err != nil || !entry.Type().IsRegular() {
			continue
		}
		info, err := entry.Info()
		if err != nil || now.Sub(info.ModTime()) < cleanupDelay {
			continue
		}
		// DELETE is idempotent when another node has already handled this ID.
		if err := s.deleteUpload(ctx, id); err != nil {
			log.Warn().Err(err).Msg("storage: will retry unpublished attachment cleanup")
			continue
		}
		if err := os.Remove(filepath.Join(s.cleanupDir, id)); err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Warn().Err(err).Msg("storage: remove attachment cleanup marker")
		}
	}
}
