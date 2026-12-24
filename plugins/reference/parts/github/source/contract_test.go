package source

import (
	"testing"

	"github.com/cocofhu/grasp/plugins/reference/testdata/referencetest"
)

func TestSourceContract(t *testing.T) {
	referencetest.RunContractTests(t, IssueOrPull)
	referencetest.RunContractTests(t, Discussion)
}
