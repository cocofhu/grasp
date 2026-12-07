package artifacttest

import "testing"

func TestFakeContract(t *testing.T) {
	RunContract(t, func(_ *testing.T, limit int64, runs map[string]bool) Store {
		return NewFake(limit, runs)
	})
}
