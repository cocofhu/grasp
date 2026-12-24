package artifacttest

import "testing"

func TestFakeContract(t *testing.T) {
	RunContract(t, func(_ *testing.T, limit int64) Store {
		return NewFake(limit)
	})
}
