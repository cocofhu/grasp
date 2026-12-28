package subdomain_test

import (
	"testing"

	"github.com/cocofhu/grasp/plugins/preview/internal/address"
	"github.com/cocofhu/grasp/plugins/preview/internal/addresstest"
	"github.com/cocofhu/grasp/plugins/preview/internal/subdomain"
)

func TestContract(t *testing.T) {
	addresstest.RunContractTests(t, address.Subdomain, subdomain.New)
}
