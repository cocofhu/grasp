package changestest_test

import (
	"testing"

	changesapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes"
	"github.com/cocofhu/grasp/plugins/workspace-changes/changestest"
)

func TestMemoryReaderContract(t *testing.T) {
	changestest.TestReaderContract(t, func(_ *testing.T, fixture changestest.ReaderFixture) changesapi.Reader {
		return changestest.NewReader(fixture)
	})
}
