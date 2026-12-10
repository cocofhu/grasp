package deepseekharness

import (
	"testing"

	"github.com/cocofhu/grasp/internal/runtime/adaptertest"
)

func TestAgentAdapterContract(t *testing.T) {
	adaptertest.RunContractTests(t, New[*adaptertest.Probe])
}
