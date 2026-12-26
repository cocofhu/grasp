package storage

import (
	"context"
	"time"

	"gorm.io/gorm"

	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/internal/store"
	"github.com/cocofhu/grasp/plugins/storage/objectstore"
)

// Bundles shares immutable launch inputs and independent, revocable grants
// between controllers of the same installation.
type Bundles interface {
	Publish(ctx context.Context, name string, ttl time.Duration, inputs ...[]byte) (sandboxrecord.BundleSet, error)
	Read(ctx context.Context, ref, token string) ([]byte, error)
	Revoke(ctx context.Context, grant string) error
	Sweep(ctx context.Context) error
}

func NewBundles(db *gorm.DB, objects objectstore.ImmutableBucket) Bundles {
	return store.NewBundles(db, objects)
}
