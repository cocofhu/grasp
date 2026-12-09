package workspacechanges

import (
	"testing"

	"github.com/cocofhu/grasp/internal/plugin"
	changesapi "github.com/cocofhu/grasp/internal/workspacechanges/api"
)

func TestPluginEnablesWorkspaceChanges(t *testing.T) {
	host, err := plugin.Load(Plugin())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := changesapi.Feature.Get(host); !ok {
		t.Fatal("the plugin does not provide the workspace changes feature")
	}
	if _, ok := changesapi.Feature.Get(plugin.NewHost()); ok {
		t.Fatal("an empty host reports the workspace changes feature")
	}
}
