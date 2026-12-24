package s3_test

import (
	"context"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/storage/filestore/api"
	"github.com/cocofhu/grasp/plugins/storage/filestore/filestoretest"
	"github.com/cocofhu/grasp/plugins/storage/filestore/s3"
)

func TestS3BackendContract(t *testing.T) {
	filestoretest.RunContractTests(t, func(_ context.Context, root string) (api.Backend, error) {
		return s3.New(databasetest.Bucket(root)), nil
	})
}
