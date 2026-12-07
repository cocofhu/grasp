package local_test

import (
	"testing"

	"github.com/cocofhu/grasp/internal/filestore/filestoretest"
	"github.com/cocofhu/grasp/internal/filestore/local"
)

func TestLocalBackendContract(t *testing.T) {
	filestoretest.RunContractTests(t, local.New)
}
