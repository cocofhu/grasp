package direct_test

import (
	"testing"

	"github.com/cocofhu/grasp/internal/previewexpose/api"
	"github.com/cocofhu/grasp/internal/previewexpose/previewexposetest"
	"github.com/cocofhu/grasp/internal/previewexpose/provider/direct"
)

func TestContract(t *testing.T) {
	previewexposetest.RunContractTests(t, api.Direct, direct.New)
}
