// Package store publishes immutable catalog snapshots and guards the current
// reference with a database compare-and-swap.
package store

import (
	"context"
	"errors"
	"io"
	"os"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/plugins/agent/catalog/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
	"github.com/cocofhu/grasp/plugins/storage/filestore"
)

var ErrConflict = errors.New("agent catalog changed during edit, reload and retry")

type Versions struct {
	db    database.Handle
	files *filestore.Store
	name  string
	// Keep concurrent reads and private edits independent, but drain both
	// before removing the scratch tree or closing the profile cache.
	lifetime sync.RWMutex
	closed   bool
	mu       sync.Mutex
	scratch  string
	cached   string
	revision int64
	profiles *profileCache
}

// New verifies the current snapshot before exposing the service.
func New(db *gorm.DB, name string) (*Versions, error) {
	files, err := filestore.FromDB(db)
	if err != nil {
		return nil, err
	}
	root, err := os.MkdirTemp("", "grasp-catalog-*")
	if err != nil {
		return nil, err
	}
	v := &Versions{db: database.NewHandle(db), files: files, name: name, scratch: root}
	// Seed the empty head once. A conditional revision increment then fences
	// even the first pair of writers on drivers that count matched rows.
	if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&schema.CatalogHead{Name: name}).Error; err != nil {
		_ = v.Close()
		return nil, err
	}
	if _, err := v.View(); err != nil {
		_ = v.Close()
		return nil, err
	}
	return v, nil
}

func (v *Versions) Close() error {
	v.lifetime.Lock()
	defer v.lifetime.Unlock()
	if v.closed {
		return nil
	}
	v.closed = true
	if v.profiles != nil {
		return errors.Join(v.profiles.client.Close(), os.RemoveAll(v.scratch))
	}
	return os.RemoveAll(v.scratch)
}

func (v *Versions) current(ctx context.Context) (schema.CatalogHead, error) {
	var h schema.CatalogHead
	err := v.db.For(ctx).WithContext(ctx).Where("name = ?", v.name).Take(&h).Error
	return h, err
}

// View checks SQL on every read. Previously returned paths may still be in use
// by a sandbox builder, so they are immutable until shutdown.
func (v *Versions) View() (string, error) {
	v.lifetime.RLock()
	defer v.lifetime.RUnlock()
	if v.closed {
		return "", os.ErrClosed
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	h, err := v.current(ctx)
	if err != nil {
		return "", err
	}
	return v.viewAt(ctx, h)
}

func (v *Versions) viewAt(ctx context.Context, h schema.CatalogHead) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if h.Revision == v.revision && v.cached != "" {
		if info, err := os.Stat(v.cached); err == nil && info.IsDir() {
			return v.cached, nil
		}
	}
	root, err := v.checkout(ctx, h)
	if err != nil {
		return "", err
	}
	// A read begun before a concurrent publication can arrive here last.
	if h.Revision >= v.revision {
		v.cached = root
		v.revision = h.Revision
	}
	return root, nil
}

// Edit never exposes an uncommitted tree. Work on a private checkout, upload
// all bytes first, then make a single conditional SQL change.
func (v *Versions) Edit(change func(root string) error) error {
	v.lifetime.RLock()
	defer v.lifetime.RUnlock()
	if v.closed {
		return os.ErrClosed
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	h, err := v.current(ctx)
	if err != nil {
		return err
	}
	root, err := v.checkout(ctx, h)
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(root) }()
	if err := change(root); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(v.scratch, "upload-*")
	if err != nil {
		return err
	}
	defer func() { _ = tmp.Close(); _ = os.Remove(tmp.Name()) }()
	if err := pack(tmp, root); err != nil {
		return err
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return err
	}
	ref, _, err := v.files.Put(ctx, tmp, filestore.Binary)
	if err != nil {
		return err
	}
	db := v.db.For(ctx).WithContext(ctx)
	result := db.Model(&schema.CatalogHead{}).
		Where("name = ? AND revision = ?", v.name, h.Revision).
		Updates(map[string]any{"revision": h.Revision + 1, "payload": ref})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrConflict
	}
	return nil
}

func (v *Versions) checkout(ctx context.Context, h schema.CatalogHead) (string, error) {
	root, err := os.MkdirTemp(v.scratch, "tree-*")
	if err != nil {
		return "", err
	}
	if h.Revision == 0 {
		return root, nil
	}
	if err := v.restore(ctx, root, h.Payload); err != nil {
		_ = os.RemoveAll(root)
		return "", err
	}
	return root, nil
}

func (v *Versions) restore(ctx context.Context, root, ref string) error {
	tmp, err := os.CreateTemp(v.scratch, "read-*")
	if err != nil {
		return err
	}
	defer func() { _ = tmp.Close(); _ = os.Remove(tmp.Name()) }()
	if err := v.files.CopyVerified(ctx, ref, tmp); err != nil {
		return err
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return err
	}
	return unpack(tmp, root)
}
