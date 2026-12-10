package filestore

import (
	"context"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/cocofhu/grasp/internal/config"

	"github.com/cocofhu/grasp/internal/filestore/api"
	"github.com/cocofhu/grasp/internal/filestore/filestoretest"
	"github.com/cocofhu/grasp/internal/s3store/s3test"
)

func TestRegisteredBackendsRunContract(t *testing.T) {
	names := newRegistry(config.StorageS3Config{}).Names()
	if !slices.Contains(names, api.Local) || !slices.Contains(names, api.S3) {
		t.Fatal("local and S3 file backends must both be registered")
	}
	for _, name := range names {
		t.Run(string(name), func(t *testing.T) {
			var cfg config.StorageS3Config
			if name == api.S3 {
				cfg = s3test.Config(t)
			}
			filestoretest.RunContractTests(t, func(ctx context.Context, root string) (api.Backend, error) {
				cfg.Prefix = uuid.NewString()
				provider, ok := newRegistry(cfg).Lookup(name)
				if !ok || provider == nil {
					t.Fatalf("registered provider %q could not be resolved", name)
				}
				return provider(ctx, root)
			})
		})
	}
}
