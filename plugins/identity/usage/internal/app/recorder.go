package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"github.com/rs/zerolog/log"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/storage/database"
	"github.com/cocofhu/grasp/plugins/storage/objectstore"
)

const recorderName = "grasp-token-ledger"

// Recorder keeps a write-ahead journal on persistent storage, independent of
// database availability. Files contain accounting metadata only, never prompts
// or credentials. SQL receipts make replay safe after an uncertain commit.
type Recorder struct {
	db     database.Handle
	bucket objectstore.Bucket
	mu     sync.Mutex
	stop   chan struct{}
	done   chan struct{}
	once   sync.Once
	// Preserve reports in memory as a last resort when both stores fail. Such
	// a failure is logged at Error; it cannot be made durable without storage.
	unsaved map[string]pendingReport
}

func (r *Recorder) Name() string { return recorderName }

func (r *Recorder) Initialize(db *gorm.DB) error {
	r.db = database.NewHandle(db)
	return nil
}

// Start installs the recorder before workers begin, replays the journal and
// keeps retrying pending reports.
func Start(db *gorm.DB, bucket objectstore.Bucket) (*Recorder, error) {
	if bucket == nil {
		return nil, errors.New("token ledger bucket required")
	}
	r := &Recorder{bucket: bucket, stop: make(chan struct{}), done: make(chan struct{}), unsaved: map[string]pendingReport{}}
	if err := db.Use(r); err != nil {
		return nil, err
	}
	r.Flush()
	go func() {
		defer close(r.done)
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-r.stop:
				return
			case <-ticker.C:
				r.Flush()
			}
		}
	}()
	return r, nil
}

func (r *Recorder) Close() { r.once.Do(func() { close(r.stop) }); <-r.done }

// The digest makes every distinct report immutable. In particular, replaying
// a partial report cannot overwrite or unlink a peer's later final report.
func reportKey(raw []byte) string { return fmt.Sprintf("reports/%x.json", sha256.Sum256(raw)) }

func (r *Recorder) record(report pendingReport) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.save(report)
}

func (r *Recorder) save(report pendingReport) {
	id := report.Receipt.ID
	if previous, ok := r.unsaved[id]; ok && !replaceReport(previous.Receipt, report.Receipt) {
		report = previous
	}
	raw, err := json.Marshal(report)
	key := reportKey(raw)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err == nil {
		_, err = r.bucket.Put(ctx, key, bytes.NewReader(raw))
	}
	sqlErr := r.commit(report)
	if sqlErr != nil && err != nil {
		r.unsaved[id] = report
		log.Error().Err(errors.Join(err, sqlErr)).Str("report_id", id).Msg("token accounting storage unavailable, retaining report in memory")
		return
	}
	delete(r.unsaved, id)
	if sqlErr != nil {
		log.Warn().Err(sqlErr).Msg("token report journaled, database replay pending")
		return
	}
	if err == nil {
		if err := r.bucket.Delete(ctx, key); err != nil {
			log.Warn().Err(err).Msg("remove committed token journal")
		}
	}
}

func (r *Recorder) commit(report pendingReport) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return commitReport(r.db.For(ctx).WithContext(ctx), report)
}

// Flush can race with other controllers. SQL receipts choose the winning
// report and make a second attempt after a lost acknowledgement safe.
func (r *Recorder) Flush() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, report := range r.unsaved {
		r.save(report)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	keys, err := r.bucket.List(ctx, "reports")
	if err != nil {
		log.Warn().Err(err).Msg("list token ledger journal")
		return
	}
	for _, key := range keys {
		if ctx.Err() != nil {
			return
		}
		stream, err := r.bucket.Open(ctx, key)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			log.Warn().Err(err).Msg("open token ledger event")
			continue
		}
		raw, err := io.ReadAll(io.LimitReader(stream, 4<<20))
		var report pendingReport
		if errors.Join(err, stream.Close()) != nil || key != reportKey(raw) || json.Unmarshal(raw, &report) != nil || len(report.Receipt.ID) != 64 {
			log.Error().Msg("invalid token report retained in journal")
			continue
		}
		if err := r.commit(report); err != nil {
			return
		}
		if err := r.bucket.Delete(ctx, key); err != nil {
			log.Warn().Err(err).Msg("remove token journal")
		}
	}
}

// Pending includes journal events and reports awaiting either store.
func Pending(db *gorm.DB) int {
	r, ok := db.Config.Plugins[recorderName].(*Recorder)
	if !ok {
		return 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	keys, err := r.bucket.List(ctx, "reports")
	if err != nil {
		return len(r.unsaved) + 1
	}
	return len(r.unsaved) + len(keys)
}
