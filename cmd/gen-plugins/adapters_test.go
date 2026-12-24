package main

import (
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/buildmanifest"
)

func TestAdapterAndLateBindings(t *testing.T) {
	root := featureFixture(t)
	httpPlugin := buildmanifest.Plugin{Name: "http", Server: true}
	mcpPlugin := buildmanifest.Plugin{Name: "mcp", Server: true}
	featureSource(t, root, "http", "", "Routes *struct{}")
	featureSource(t, root, "mcp", "", "Host *struct{Marker bool}")
	p := selectedFeature("knowledge")
	p.Mount = true
	p.Tools = []buildmanifest.Tool{{Name: "search_knowledge", Group: "conversation"}}
	featureSource(t, root, p.Name, "", "Search func(string)string `cap:\"knowledge.search\"`")
	fields := "type Inputs struct{Query func(string)string `cap:\"knowledge.search\"`; Index *int `optional:\"true\"` }\n"
	fixture(t, root, "plugins/knowledge/routes/routes.go", "package routes\n"+fields+"func Mount(group any,in Inputs){}")
	fixture(t, root, "plugins/knowledge/tools/tools.go", "package tools\n"+fields+"func Bind(host any,in Inputs) []string{return nil}")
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
		{"invalid connect", "type Bindings struct{};func(Outputs) Connect(Bindings){}", "Connect(Bindings) error"},
		{"unresolved connect", "type Bindings struct{Missing string};func(Outputs) Connect(Bindings)error{return nil}", "missing provider"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := featureFixture(t)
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
