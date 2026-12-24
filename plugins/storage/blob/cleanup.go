package blob

import (
	"context"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/plugins/storage/objectstore"
)

const cleanupDelay = 5 * time.Minute

// StartCleanup replays unfinished uploads from the installation's bucket.
func (store *Objects) StartCleanup(bucket objectstore.Bucket) func() {
	store.journal = bucket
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

// Record intent before either PUT. Successful publication is the metadata
// object itself. A crash before marker removal cannot erase a published blob.
func (s *Objects) track(ctx context.Context, id string) error {
	if s.journal == nil {
		return nil
	}
	_, err := s.journal.Put(ctx, "cleanup/"+id, strings.NewReader(strconv.FormatInt(time.Now().Unix(), 10)))
	return err
}

func (s *Objects) published(ctx context.Context, id string) {
	if s.journal != nil {
		if err := s.journal.Delete(ctx, "cleanup/"+id); err != nil {
			log.Warn().Err(err).Msg("storage: retained attachment cleanup marker")
		}
	}
}

func (s *Objects) deleteUpload(ctx context.Context, id string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	key := attachmentKey(id)
	return errors.Join(s.objects.Delete(ctx, key+"meta.json"), s.objects.Delete(ctx, key+"blob"))
}

func (s *Objects) retryCleanup(ctx context.Context, now time.Time) {
	keys, err := s.journal.List(ctx, "cleanup")
	if err != nil {
		log.Warn().Err(err).Msg("storage: list attachment cleanup journal")
		return
	}
	for _, key := range keys {
		if ctx.Err() != nil {
			return
		}
		id := strings.TrimPrefix(key, "cleanup/")
		if _, err := hex.DecodeString(id); len(id) != 32 || err != nil {
			continue
		}
		marker, err := s.journal.Open(ctx, key)
		if err != nil {
			continue
		}
		raw, err := io.ReadAll(io.LimitReader(marker, 32))
		if errors.Join(err, marker.Close()) != nil {
			continue
		}
		started, err := strconv.ParseInt(string(raw), 10, 64)
		if err != nil || now.Sub(time.Unix(started, 0)) < uploadTimeout+cleanupDelay {
			continue
		}
		meta, err := s.objects.Open(ctx, attachmentKey(id)+"meta.json")
		switch {
		case err == nil:
			_ = meta.Close()
		case errors.Is(err, os.ErrNotExist):
			if err := s.deleteUpload(ctx, id); err != nil {
				log.Warn().Err(err).Msg("storage: retry attachment cleanup")
				continue
			}
		default:
			continue
		}
		s.published(ctx, id)
	}
}
