package archguard

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"strings"
	"testing"
)

func inspectPluginAssembly(filename string, file *ast.File, info *types.Info, report func(finding)) {
	host := strings.HasPrefix(filename, "cmd/grasp/")
	if !host && !strings.HasPrefix(filename, "plugins/") {
		return
	}
	ast.Inspect(file, func(node ast.Node) bool {
		switch n := node.(type) {
		case *ast.Ident:
			if f, ok := pluginAssemblyFinding(filename, info.Uses[n]); ok {
				report(f)
			}
		case *ast.AssignStmt:
			if host {
				for _, lhs := range n.Lhs {
					if writesHTTPPort(lhs, info) {
						report(finding{rule: pluginRule, location: filename, detail: "bind HTTP dependencies through handlers.Runtime, not individual Handlers fields"})
					}
				}
			}
		}
		return true
	})
}

// These ports are created once by the plugin owning the data. Match the
// resolved symbol, including a renamed import or a saved function value.
// Transaction-scoped operations may still use the database handle directly.
func pluginAssemblyFinding(file string, obj types.Object) (finding, bool) {
	fn, ok := obj.(*types.Func)
	if !ok || fn.Pkg() == nil {
		return finding{}, false
	}
	pkg, ok := strings.CutPrefix(fn.Pkg().Path(), pluginImportPrefix)
	if !ok {
		return finding{}, false
	}
	var message string
	switch pkg + "." + fn.Name() {
	case "conversation/records/api/storage.NewRecords", "conversation/records/api/storage.ProjectSessions",
		"conversation/records/api/storage.NewGuardedRecords", "conversation/queue.NewExecutionRecords",
		"conversation/queue.NewPendingStore", "conversation/queue.OpenPendingStore":
		if !strings.HasPrefix(file, "plugins/conversation/") {
			message = "inject records and execution guards from Conversation"
		}
	case "sandbox/records/api/storage.NewRecords":
		if !strings.HasPrefix(file, "plugins/sandbox/") {
			message = "inject resident access from Sandbox"
		}
	case "conversation/records/api/storage.NewFileDeliveryReplies":
		if !strings.HasPrefix(file, "plugins/conversation/") {
			message = "inject the reply writer from Conversation"
		}
	case "identity/installation/api/capacity.NewLock":
		if !strings.HasPrefix(file, "plugins/identity/") {
			message = "inject the installation capacity lock from Identity"
		}
	case "mcp/host.SetSessionSource":
		if !strings.HasPrefix(file, "plugins/mcp/") {
			message = "bind the session source in MCP.Connect"
		}
	}
	if message == "" {
		return finding{}, false
	}
	return finding{rule: pluginRule, location: file, detail: message + " instead of using " + pkg + "." + fn.Name()}, true
}

func writesHTTPPort(lhs ast.Expr, info *types.Info) bool {
	selector, ok := ast.Unparen(lhs).(*ast.SelectorExpr)
	if !ok {
		return false
	}
	selection := info.Selections[selector]
	return selection != nil && selection.Kind() == types.FieldVal && typeID(selection.Recv()) == pluginImportPrefix+"http/handlers.Handlers"
}

func TestPluginAssemblyOwnership(t *testing.T) {
	for _, tc := range []struct {
		caller, pkg, name string
		reject            bool
	}{
		{"sandbox", "conversation/records/api/storage", "NewRecords", true},
		{"sandbox", "conversation/records/api/storage", "ProjectSessions", true},
		{"sandbox", "conversation/records/api/storage", "NewFileDeliveryReplies", true},
		{"agent-loop", "conversation/records/api/storage", "NewFileDeliveryReplies", true},
		{"sandbox", "identity/installation/api/capacity", "NewLock", true},
		{"http", "mcp/host", "SetSessionSource", true},
		{"mcp", "mcp/host", "SetSessionSource", false},
		{"identity", "identity/installation/api/capacity", "NewLock", false},
		{"agent-loop", "conversation/records/api/storage", "NewRecords", true},
		{"agent-loop", "conversation/records/api/storage", "NewGuardedRecords", true},
		{"agent-loop", "conversation/queue", "NewExecutionRecords", true},
		{"agent-loop", "conversation/queue", "NewPendingStore", true},
		{"agent-loop", "conversation/queue", "OpenPendingStore", true},
		{"agent-loop", "sandbox/records/api/storage", "NewRecords", true},
		{"conversation", "conversation/queue", "NewExecutionRecords", false},
		{"conversation", "conversation/records/api/storage", "NewGuardedRecords", false},
		{"sandbox", "sandbox/records/api/storage", "NewRecords", false},
	} {
		pkg := types.NewPackage(pluginImportPrefix+tc.pkg, "alias")
		fn := types.NewFunc(token.NoPos, pkg, tc.name, types.NewSignatureType(nil, nil, nil, nil, nil, false))
		if _, got := pluginAssemblyFinding("plugins/"+tc.caller+"/file.go", fn); got != tc.reject {
			t.Errorf("%s uses %s.%s: rejected=%v", tc.caller, tc.pkg, tc.name, got)
		}
	}
}

func TestHostBindsRuntimeAsAUnit(t *testing.T) {
	fs := token.NewFileSet()
	f, err := parser.ParseFile(fs, "handlers.go", `package handlers
 type Handlers struct{Port int}
 type Runtime struct{Port int}
 type Alias = Handlers
 func wire(h *Alias, in Runtime){ h.Port, in.Port = in.Port, h.Port }
 `, 0)
	if err != nil {
		t.Fatal(err)
	}
	info := &types.Info{Selections: map[*ast.SelectorExpr]*types.Selection{}}
	if _, err := new(types.Config).Check(pluginImportPrefix+"http/handlers", fs, []*ast.File{f}, info); err != nil {
		t.Fatal(err)
	}
	assignment := f.Decls[3].(*ast.FuncDecl).Body.List[0].(*ast.AssignStmt)
	if !writesHTTPPort(assignment.Lhs[0], info) || writesHTTPPort(assignment.Lhs[1], info) {
		t.Fatal("must distinguish Handlers from the runtime inputs")
	}
}
