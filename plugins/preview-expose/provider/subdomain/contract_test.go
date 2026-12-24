package subdomain_test

import (
	"testing"

	"github.com/cocofhu/grasp/plugins/preview-expose/api"
	"github.com/cocofhu/grasp/plugins/preview-expose/previewexposetest"
	"github.com/cocofhu/grasp/plugins/preview-expose/provider/subdomain"
)

func TestContract(t *testing.T) {
	previewexposetest.RunContractTests(t, api.Subdomain, subdomain.New)
}
