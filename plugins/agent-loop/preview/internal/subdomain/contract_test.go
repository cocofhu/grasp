package subdomain_test

import (
	"testing"

	"github.com/cocofhu/grasp/plugins/agent-loop/preview/internal/address"
	"github.com/cocofhu/grasp/plugins/agent-loop/preview/internal/addresstest"
	"github.com/cocofhu/grasp/plugins/agent-loop/preview/internal/subdomain"
)

func TestContract(t *testing.T) {
	addresstest.RunContractTests(t, address.Subdomain, subdomain.New)
}
