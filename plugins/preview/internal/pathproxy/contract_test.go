package pathproxy_test

import (
	"testing"

	"github.com/cocofhu/grasp/plugins/preview/internal/address"
	"github.com/cocofhu/grasp/plugins/preview/internal/addresstest"
	"github.com/cocofhu/grasp/plugins/preview/internal/pathproxy"
)

func TestContract(t *testing.T) {
	addresstest.RunContractTests(t, address.None, pathproxy.New)
}
