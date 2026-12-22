package mcptest

import (
	"testing"

	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
)

func TestGrantAndEnd(t *testing.T) {
	h := mcp.NewHost(nil)
	tok := Grant(h, "r")
	other := Grant(h, "o")
	if !h.AuthorizeSession("r", tok) || h.AuthorizeSession("r", other) {
		t.Fatal("granted scope must accept only its own token")
	}
	h.SetActiveSession("r", nil, "")
	End(h, "r")
	if h.AuthorizeSession("r", tok) || h.ActiveCaps("r") != nil {
		t.Fatal("ended scope must reject its token and drop host state")
	}
	if !h.AuthorizeSession("o", other) {
		t.Fatal("ending one scope affected another")
	}
}
