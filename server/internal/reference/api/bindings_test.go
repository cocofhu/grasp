package api

import (
	"testing"

	"github.com/cocofhu/grasp/internal/plugin"
)

func TestBindUsesTheProvidedImplementation(t *testing.T) {
	service := &unavailable{}
	host, err := plugin.Load(provider{service})
	if err != nil {
		t.Fatal(err)
	}
	if Bind(host) != service {
		t.Fatal("Bind did not return the registered service")
	}
}

type provider struct{ service Module }

func (provider) Name() string { return "reference" }

func (p provider) Register(h *plugin.Host) error { return Implementation.Provide(h, p.service) }
