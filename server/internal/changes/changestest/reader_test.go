package changestest_test

import (
	"testing"

	"github.com/cocofhu/grasp/internal/changes/api"
	"github.com/cocofhu/grasp/internal/changes/changestest"
)

func TestMemoryReaderContract(t *testing.T) {
	changestest.TestReaderContract(t, func(_ *testing.T, fixture changestest.ReaderFixture) api.Reader {
		return changestest.NewReader(fixture)
	})
}
