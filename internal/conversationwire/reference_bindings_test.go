package conversationwire

import (
	"testing"

	"github.com/cocofhu/grasp/internal/plugin"
)

func TestBindUsesTheProvidedImplementation(t *testing.T) {
	service := &unavailableReferences{}
	host, err := plugin.Load(provider{service})
	if err != nil {
		t.Fatal(err)
	}
	if BindReferences(host) != service {
		t.Fatal("BindReferences did not return the registered service")
	}
}

type provider struct{ service ReferenceService }

func (provider) Name() string { return "reference" }

func (p provider) Register(h *plugin.Host) error { return ReferenceProvider.Provide(h, p.service) }
