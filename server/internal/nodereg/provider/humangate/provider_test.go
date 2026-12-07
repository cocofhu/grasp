package humangate

import (
	"testing"

	"github.com/cocofhu/grasp/internal/nodereg/noderegtest"
)

func TestNodeExecutionContract(t *testing.T) {
	noderegtest.RunContractTests(t, New)
}
