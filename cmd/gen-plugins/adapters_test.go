package main

import (
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/buildmanifest"
)

func TestAdapterAndLateBindings(t *testing.T) {
	root := adapterFixture(t)
	httpPlugin := buildmanifest.Plugin{Name: "http", Server: true}
	mcpPlugin := buildmanifest.Plugin{Name: "mcp", Server: true}
	featureSource(t, root, "http", "", "Routes *struct{}; First int `group:\"checks\"`")
	featureSource(t, root, "mcp", "", "Host *struct{Marker bool}; Second int `group:\"checks\"`")
	p := selectedFeature("knowledge")
	p.Mount = true
	p.Tools = []buildmanifest.Tool{{Name: "search_knowledge", Group: "conversation"}}
	featureSource(t, root, p.Name, "", "Search func(string)string `cap:\"knowledge.search\"`")
	fields := "type Inputs struct{Checks []int `group:\"checks\"`; Query func(string)string `cap:\"knowledge.search\"`; Index *int `optional:\"true\"` }\n"
	fixture(t, root, "plugins/knowledge/routes/routes.go", "package routes\n"+fields+"func Mount(group any,in Inputs){}")
	fixture(t, root, "plugins/knowledge/tools/tools.go", "package tools\nimport api \"github.com/cocofhu/grasp/plugins/agent/api/tool\"\n"+fields+"func Bind(host any,in Inputs) []api.Tool{return nil}")
	fixture(t, root, "plugins/http/connect.go", "package example\n"+strings.Replace(fields, "Inputs", "Bindings", 1)+"func (o Outputs)Connect(in Bindings)error{return nil}")
	plan, err := planFeatures(root, []buildmanifest.Plugin{httpPlugin, mcpPlugin, p})
	if err != nil {
		t.Fatal(err)
	}
	code, err := renderGo("main", plan)
	if err != nil {
		t.Fatal(err)
	}
	routes, err := renderRoutes(plan.order, plan.routes)
	if err != nil {
		t.Fatal(err)
	}
	tools, err := renderMCP(plan.order, plan.tools)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"routes.Knowledge.Query = feature_knowledgeOut.Search", "tools.Knowledge.Query = feature_knowledgeOut.Search", "tools.Knowledge.Index = nil",
		"routes.Knowledge.Checks = append(routes.Knowledge.Checks[:0:0], result.Http.First, result.Mcp.Second)",
		"tools.Knowledge.Checks = append(tools.Knowledge.Checks[:0:0], result.Http.First, result.Mcp.Second)",
		"result.Http.Connect(pluginHttp.Bindings{", "routes_knowledge.Mount(groups(\"knowledge\"), inputs.Knowledge)", "toolsKnowledge.Bind(host, inputs.Knowledge)",
	} {
		if !strings.Contains(string(code)+string(routes)+string(tools), want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Index(string(code), "result.Http.Connect(") < strings.Index(string(code), "feature_knowledgeOut,") || strings.Index(string(code), "result.Mcp.Host.InstallTools(") < strings.Index(string(code), "result.Http.Connect(") {
		t.Fatalf("invalid installation order:\n%s", code)
	}
}

func TestRejectedAdapterBindings(t *testing.T) {
	for _, tc := range []struct{ name, code, want string }{
		{"missing", "type Inputs struct{Missing int};func Mount(g any,in Inputs){}", "missing provider"},
		{"wrong type", "type Inputs struct{Value string `cap:\"answer\"`};func Mount(g any,in Inputs){}", "supplies int"},
		{"missing HTTP", "type Inputs struct{};func Mount(g any,in Inputs){}", "adapter needs http"},
		{"ignored error", "func Mount(g,h any)error{return nil}", "invalid Mount signature"},
		{"dropped inputs", "type Inputs struct{};func Mount(g,h any){}", "last Mount argument must be Inputs"},
		{"pointer connect", "type Bindings struct{};func(o *Outputs) Connect(Bindings)error{o.Answer=0;return nil}", "func (Outputs) Connect(Bindings) error"},
		{"invalid connect", "type Bindings struct{};func(Outputs) Connect(Bindings){}", "Connect(Bindings) error"},
		{"unresolved connect", "type Bindings struct{Missing string};func(Outputs) Connect(Bindings)error{return nil}", "missing provider"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := adapterFixture(t)
			p := selectedFeature("example")
			featureSource(t, root, p.Name, "", "Answer int `cap:\"answer\"`")
			var list []buildmanifest.Plugin
			if tc.name != "missing HTTP" {
				featureSource(t, root, "http", "", "")
				list = append(list, buildmanifest.Plugin{Name: "http", Server: true})
			}
			if strings.HasSuffix(tc.name, "connect") {
				fixture(t, root, "plugins/example/connect.go", "package example\n"+tc.code)
			} else {
				p.Mount = true
				fixture(t, root, "plugins/example/routes/routes.go", "package routes\n"+tc.code)
			}
			_, err := planFeatures(root, append(list, p))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %s", err, tc.want)
			}
		})
	}
}

func adapterFixture(t *testing.T) string {
	t.Helper()
	root := featureFixture(t)
	fixture(t, root, "plugins/http/mount/groups.go", "package mount\ntype Groups struct{}\nfunc(Groups) Public(){}")
	fixture(t, root, "plugins/http/handlers/handlers.go", "package handlers\ntype Handlers struct{}\nfunc(*Handlers) Read(){}")
	fixture(t, root, "plugins/agent/api/tool/tool.go", "package tool\ntype Tool struct{ Name string }")
	fixture(t, root, "plugins/mcp/host/host.go", "package host\ntype Host struct{}\nfunc(*Host) Serve(){}")
	fixture(t, root, "plugins/http/transport.go", `package example
 import(
 _ "github.com/cocofhu/grasp/plugins/http/mount"
 _ "github.com/cocofhu/grasp/plugins/http/handlers"
 )`)
	fixture(t, root, "plugins/mcp/transport.go", `package example
 import(
 _ "github.com/cocofhu/grasp/plugins/agent/api/tool"
 _ "github.com/cocofhu/grasp/plugins/mcp/host"
 )`)
	return root
}

func TestAdapterTransportTypes(t *testing.T) {
	for _, tc := range []struct{ name, route, tool, want string }{
		{"groups", "func Mount(g int,h any){}", "", "routes.Mount argument 1"},
		{"handlers", "func Mount(g any,h interface{Missing()}){}", "", "routes.Mount argument 2"},
		{"tool result", "", "func Bind(h any) []string{return nil}", "tools.Bind result"},
		{"tool host", "", "func Bind(h int) []api.Tool{return nil}", "tools.Bind argument 1"},
		{"interfaces", "func Mount(g interface{Public()},h interface{Read()}){}", "func Bind(h interface{Serve()}) []api.Tool{return nil}", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := adapterFixture(t)
			featureSource(t, root, "http", "", "")
			featureSource(t, root, "mcp", "", "")
			featureSource(t, root, "client", "", "")
			p := selectedFeature("client")
			if tc.route != "" {
				p.Mount = true
				fixture(t, root, "plugins/client/routes/routes.go", "package routes\n"+tc.route)
			}
			if tc.tool != "" {
				p.Tools = []buildmanifest.Tool{{Name: "search", Group: "conversation"}}
				fixture(t, root, "plugins/client/tools/tools.go", "package tools\nimport api \"github.com/cocofhu/grasp/plugins/agent/api/tool\"\nvar _ api.Tool\n"+tc.tool)
			}
			_, err := planFeatures(root, []buildmanifest.Plugin{{Name: "http", Server: true}, {Name: "mcp", Server: true}, p})
			if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("want %q, got %v", tc.want, err)
			}
		})
	}
}

func TestMissingToolTransport(t *testing.T) {
	root := adapterFixture(t)
	featureSource(t, root, "client", "", "")
	p := selectedFeature("client")
	p.Tools = []buildmanifest.Tool{{Name: "search", Group: "conversation"}}
	fixture(t, root, "plugins/client/tools/tools.go", "package tools\nimport api \"github.com/cocofhu/grasp/plugins/agent/api/tool\"\nfunc Bind(h any) []api.Tool{return nil}")
	_, err := planFeatures(root, []buildmanifest.Plugin{p})
	if err == nil || !strings.Contains(err.Error(), "client adapter needs mcp") {
		t.Fatalf("missing transport: %v", err)
	}
}

func TestToolAliasCollisionWithoutInputs(t *testing.T) {
	root := adapterFixture(t)
	featureSource(t, root, "mcp", "", "")
	plugins := []buildmanifest.Plugin{{Name: "mcp", Server: true}}
	for _, name := range []string{"client2", "client-2"} {
		featureSource(t, root, name, "", "")
		p := selectedFeature(name)
		p.Tools = []buildmanifest.Tool{{Name: strings.ReplaceAll(name, "-", "_"), Group: "conversation"}}
		fixture(t, root, "plugins/"+name+"/tools/tools.go", `package tools
import api "github.com/cocofhu/grasp/plugins/agent/api/tool"
func Bind(h any) []api.Tool {return nil}`)
		plugins = append(plugins, p)
	}
	_, err := planFeatures(root, plugins)
	if err == nil || !strings.Contains(err.Error(), "client2 and client-2 generate the same MCP import alias toolsClient2") {
		t.Fatalf("ambiguous tool imports: %v", err)
	}
}
