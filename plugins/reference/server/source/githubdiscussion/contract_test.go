package githubdiscussion

import (
	"testing"

	"github.com/cocofhu/grasp/plugins/reference/testdata/referencetest"
)

func TestSourceContract(t *testing.T) {
	referencetest.RunContractTests(t, New)
}
