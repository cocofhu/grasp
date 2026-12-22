package local_test

import (
	"testing"

	"github.com/cocofhu/grasp/plugins/storage/filestore/filestoretest"
	"github.com/cocofhu/grasp/plugins/storage/filestore/local"
)

func TestLocalBackendContract(t *testing.T) {
	filestoretest.RunContractTests(t, local.New)
}
