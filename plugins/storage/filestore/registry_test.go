package filestore

import (
	"slices"
	"testing"

	"github.com/cocofhu/grasp/plugins/storage/filestore/api"
	"github.com/cocofhu/grasp/plugins/storage/filestore/filestoretest"
)

func TestRegisteredBackendsRunContract(t *testing.T) {
	registry := newRegistry()
	names := registry.Names()
	if !slices.Contains(names, api.Local) {
		t.Fatal("the local file backend must remain registered")
	}
	for _, name := range names {
		t.Run(string(name), func(t *testing.T) {
			provider, ok := registry.Lookup(name)
			if !ok || provider == nil {
				t.Fatalf("registered provider %q could not be resolved", name)
			}
			filestoretest.RunContractTests(t, provider)
		})
	}
}
