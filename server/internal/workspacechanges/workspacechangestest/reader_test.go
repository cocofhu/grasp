package workspacechangestest_test

import (
	"testing"

	"github.com/cocofhu/grasp/internal/workspacechanges/api"
	"github.com/cocofhu/grasp/internal/workspacechanges/workspacechangestest"
)

func TestMemoryReaderContract(t *testing.T) {
	workspacechangestest.TestReaderContract(t, func(_ *testing.T, fixture workspacechangestest.ReaderFixture) api.Reader {
		return workspacechangestest.NewReader(fixture)
	})
}
