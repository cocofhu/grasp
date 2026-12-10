package blob

import (
	"fmt"
	"strings"

	"github.com/cocofhu/grasp/internal/config"
)

// NewFromConfig builds a Store from storage config. Unsupported drivers error.
func NewFromConfig(cfg *config.Config) (Store, error) {
	if cfg == nil {
		return nil, fmt.Errorf("config required")
	}
	driver := storageDriver(strings.ToLower(strings.TrimSpace(string(cfg.Storage.Driver))))
	if driver == storageDriverUnset {
		driver = storageDriverLocal
	}
	switch driver {
	case storageDriverS3:
		return NewS3(cfg.Storage.S3)
	case storageDriverLocal:
		root := strings.TrimSpace(cfg.Storage.BlobsRoot)
		if root == "" {
			root = "data/blobs"
		}
		return NewLocalFS(root)
	case storageDriverCOS:
		return nil, fmt.Errorf("storage.driver=cos is not implemented yet; use local")
	default:
		return nil, fmt.Errorf("unknown storage.driver %q", driver)
	}
}
