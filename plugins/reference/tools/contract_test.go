package tools

import (
	"testing"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	"github.com/cocofhu/grasp/plugins/mcp/toolregtest"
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
	for _, l := range []lang.Tag{lang.EN, lang.ZH} {
		got := declareReadReference(l)["description"]
		if want := prompts.Text(l, referencemsg.ToolReadReferenceDescription, nil); got != want || want == "" {
			t.Errorf("%s description = %q, want %q", l, got, want)
		}
	}
}
