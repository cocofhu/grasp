package none_test

import (
	"testing"

	"github.com/cocofhu/grasp/internal/previewexpose/api"
	"github.com/cocofhu/grasp/internal/previewexpose/previewexposetest"
	"github.com/cocofhu/grasp/internal/previewexpose/provider/none"
)

func TestContract(t *testing.T) {
	previewexposetest.RunContractTests(t, api.None, none.New)
}
