package changestest_test

import (
	"testing"

	"github.com/cocofhu/grasp/internal/worktree/api"
	"github.com/cocofhu/grasp/plugins/workspace-changes/changestest"
)

func TestMemoryReaderContract(t *testing.T) {
	changestest.TestReaderContract(t, func(_ *testing.T, fixture changestest.ReaderFixture) api.Reader {
		return changestest.NewReader(fixture)
	})
}
