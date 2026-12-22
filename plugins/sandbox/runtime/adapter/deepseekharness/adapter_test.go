package deepseekharness

import (
	"testing"

	"github.com/cocofhu/grasp/plugins/sandbox/runtime/adaptertest"
)

func TestAgentAdapterContract(t *testing.T) {
	adaptertest.RunContractTests(t, New[*adaptertest.Probe])
}
