package web

import (
	"slices"
	"testing"

	"github.com/cocofhu/grasp/kernel/registry"
)

func TestRegisterInstallsWorkspaceFramePolicy(t *testing.T) {
	for _, ancestors := range [][]string{nil, {"https://portal.example", "https://docs.example"}} {
		calls := 0
		_, err := Register(registry.Env{}, Inputs{
			FrameAncestors: ancestors,
			InstallWeb: func(got []string) {
				calls++
				if !slices.Equal(got, ancestors) {
					t.Errorf("frame ancestors = %v, want %v", got, ancestors)
				}
			},
		})
		if err != nil || calls != 1 {
			t.Fatalf("installation count = %d, err = %v", calls, err)
		}
	}
}
