package githubdiscussion

import (
	"testing"

	"github.com/cocofhu/grasp/internal/reference/testdata/referencetest"
)

func TestSourceContract(t *testing.T) {
	referencetest.RunContractTests(t, New)
}
