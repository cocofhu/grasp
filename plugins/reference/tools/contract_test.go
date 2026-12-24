package tools

import (
	"testing"

	"github.com/cocofhu/grasp/kernel/i18n"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	"github.com/cocofhu/grasp/plugins/mcp/toolregtest"
	"github.com/cocofhu/grasp/plugins/reference/api"
	referencemsg "github.com/cocofhu/grasp/plugins/reference/messages"
)

func TestProviderContract(t *testing.T) {
	toolregtest.RunContractTests(t, func() []toolapi.Tool {
		return declarations(actions{
			ReadReference: toolregtest.Action(t, "read_reference"),
		})
	})
}

func TestReadReferenceUsesPluginCatalog(t *testing.T) {
	for _, l := range []i18n.Tag{i18n.EN, i18n.ZH} {
		got := declareReadReference(l, api.ReadHelp{})["description"]
		if want := i18n.Text(l, referencemsg.ToolReadReferenceDescription, nil); got != want || want == "" {
			t.Errorf("%s description = %q, want %q", l, got, want)
		}
	}
}
