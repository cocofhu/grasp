package main

import (
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/buildmanifest"
)

func TestServiceBindings(t *testing.T) {
	root := featureFixture(t)
	fixture(t, root, "plugins/sink/plugin.go", `package sink
 import "github.com/cocofhu/grasp/kernel/registry"
 type Listener interface{Watch()}
 type Inputs struct{ Events Listener `+"`cap:\"events\" optional:\"true\"`"+` }
 type Outputs struct{}
 func Register(registry.Env,Inputs)(Outputs,error){return Outputs{},nil}
 `)
	fixture(t, root, "plugins/source/plugin.go", `package source
 import "github.com/cocofhu/grasp/kernel/registry"
 type Inputs struct{}
 type Service struct{}
 func (*Service) Watch(){}
 type Outputs struct{ Events *Service `+"`cap:\"events\"`"+` }
 func Register(registry.Env,Inputs)(Outputs,error){return Outputs{Events:&Service{}},nil}
 `)
	sink := buildmanifest.Plugin{Name: "sink", Server: true, Service: true}
	source := buildmanifest.Plugin{Name: "source", Server: true, Service: true, OwnsResources: true}
	plan, err := planFeatures(root, []buildmanifest.Plugin{sink, source})
	if err != nil {
		t.Fatal(err)
	}
	code, err := renderServices(plan)
	if err != nil {
		t.Fatal(err)
	}
	if plan.order[0].Name != "source" || !strings.Contains(string(code), "Events: out.Source.Events") || !strings.Contains(string(code), `return stop, fmt.Errorf("source.Outputs.Events is nil")`) {
		t.Fatalf("invalid service injection:\n%s", code)
	}
	plan, err = planFeatures(root, []buildmanifest.Plugin{sink})
	if err != nil {
		t.Fatal(err)
	}
	code, err = renderServices(plan)
	if err != nil || !strings.Contains(string(code), "Events: nil") || strings.Contains(string(code), "plugins/source") {
		t.Fatalf("excluded service: %v\n%s", err, code)
	}
	featureSource(t, root, "late", "", "Events int `cap:\"events\"`")
	_, err = planFeatures(root, []buildmanifest.Plugin{sink, selectedFeature("late")})
	if err == nil || !strings.Contains(err.Error(), "sink.Inputs.Events") || !strings.Contains(err.Error(), "later output plugins/late.Outputs.Events") {
		t.Fatalf("late dependency: %v", err)
	}
}

func TestEntryRequiredInEveryPhase(t *testing.T) {
	for _, decl := range []buildmanifest.Plugin{
		{Name: "test", Server: true, Service: true},
		{Name: "test", Server: true},
		selectedFeature("test"),
	} {
		root := featureFixture(t)
		fixture(t, root, "plugins/test/plugin.go", "package example\ntype Inputs struct{}\ntype Outputs struct{}\nfunc New() {}")
		_, err := planFeatures(root, []buildmanifest.Plugin{decl})
		if err == nil || !strings.Contains(err.Error(), "missing top-level Register") {
			t.Fatalf("accepted constructor for %+v: %v", decl, err)
		}
		fixture(t, root, "plugins/test/hidden.go", "package example\ntype Outputs struct{}")
		fixture(t, root, "plugins/test/plugin.go", `package example
 import "github.com/cocofhu/grasp/kernel/registry"
 type Inputs struct{}
 func Register(registry.Env,Inputs)(Outputs,error){return Outputs{},nil}
 `)
		_, err = planFeatures(root, []buildmanifest.Plugin{decl})
		if err == nil || !strings.Contains(err.Error(), "declare Outputs here") {
			t.Fatalf("accepted hidden contract for %+v: %v", decl, err)
		}
	}
}

func TestRuntimeBindings(t *testing.T) {
	root := featureFixture(t)
	service := buildmanifest.Plugin{Name: "base", Server: true, Service: true}
	server := buildmanifest.Plugin{Name: "server", Server: true}
	client := buildmanifest.Plugin{Name: "client", Server: true}
	featureSource(t, root, "base", "", "Count int")
	featureSource(t, root, "server", "Count int", "Ready *bool")
	featureSource(t, root, "client", "Flag *bool", "")
	plan, err := planFeatures(root, []buildmanifest.Plugin{client, server, service})
	if err != nil {
		t.Fatal(err)
	}
	code, err := renderGo("main", plan)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Count: out.Base.Count", "Flag: result.Server.Ready", "server.Outputs.Ready is nil", "pluginClient.Register"} {
		if !strings.Contains(string(code), want) {
			t.Errorf("missing %q in %s", want, code)
		}
	}
	tests, err := renderGo(pluginTestPackage, plan)
	if err != nil || strings.Contains(string(tests), "plugins/server") {
		t.Fatalf("test root pulled in server: %v\n%s", err, tests)
	}
	featureSource(t, root, "base", "Flag *bool `optional:\"true\"`", "Count int")
	_, err = planFeatures(root, []buildmanifest.Plugin{server, service})
	if err == nil || !strings.Contains(err.Error(), "later output plugins/server.Outputs.Ready") {
		t.Fatalf("early dependency: %v", err)
	}
}

func TestServiceOptionsArePrivate(t *testing.T) {
	root := featureFixture(t)
	owner := buildmanifest.Plugin{Name: "owner", Server: true, Service: true, Inputs: true}
	other := buildmanifest.Plugin{Name: "other", Server: true, Service: true}
	fixture(t, root, "plugins/owner/options.go", "package example\ntype Options = string")
	featureSource(t, root, "owner", "Config Options", "")
	plan, err := planFeatures(root, []buildmanifest.Plugin{owner})
	if err != nil {
		t.Fatal(err)
	}
	if got := plan.services["owner"].inputs[0].expr; got != "in.Owner" {
		t.Fatalf("option was bound to %s", got)
	}
	featureSource(t, root, "other", "Private string", "")
	_, err = planFeatures(root, []buildmanifest.Plugin{owner, other})
	if err == nil || !strings.Contains(err.Error(), "missing provider") {
		t.Fatalf("leaked Options: %v", err)
	}
	featureSource(t, root, "owner", "", "")
	_, err = planFeatures(root, []buildmanifest.Plugin{owner})
	if err == nil || !strings.Contains(err.Error(), "missing from Inputs") {
		t.Fatalf("dropped Options: %v", err)
	}
}

func TestServiceContracts(t *testing.T) {
	for _, tc := range []struct {
		input, diagnostic  string
		options, extension bool
	}{
		{"Items []string `parts:\"true\"`", "only feature roots", false, false},
		{"", "inputs requires Options", true, false},
		{"", "choose one registration phase", false, true},
	} {
		root := featureFixture(t)
		featureSource(t, root, "svc", tc.input, "")
		_, err := planFeatures(root, []buildmanifest.Plugin{{Name: "svc", Server: true, Service: true, Inputs: tc.options, Extension: tc.extension}})
		if err == nil || !strings.Contains(err.Error(), tc.diagnostic) {
			t.Errorf("want %s, got %v", tc.diagnostic, err)
		}
	}
}

func TestFeatureConsumesAllEarlierPhases(t *testing.T) {
	root := featureFixture(t)
	fixture(t, root, "cmd/grasp/config/io.go", "package config\ntype Bootstrap struct{ Debug bool }")
	service := buildmanifest.Plugin{Name: "storage", Server: true, Service: true}
	server := buildmanifest.Plugin{Name: "backend", Server: true}
	feature := selectedFeature("consumer")
	featureSource(t, root, "storage", "", "Capacity int")
	featureSource(t, root, "backend", "Limit int", "Read func()string")
	featureSource(t, root, "consumer", "Debug bool; Limit int; Read func()string", "")
	plan, err := planFeatures(root, []buildmanifest.Plugin{feature, server, service})
	if err != nil {
		t.Fatal(err)
	}
	if plan.order[0].Name != service.Name || plan.order[1].Name != server.Name {
		t.Fatalf("wrong cross-phase order: %v", plan.order)
	}
	for _, pkg := range []string{"main", pluginTestPackage} {
		code, err := renderGo(pkg, plan)
		if err != nil {
			t.Fatal(err)
		}
		if pkg == pluginTestPackage && !strings.Contains(string(code), "Storage pluginStorage.Outputs") {
			t.Fatalf("missing typed service output: %s", code)
		}
		read := "Read:  result.Backend.Read"
		if pkg == pluginTestPackage {
			read = "Read:  result.inputs.For_feature_consumer.Read"
		}
		for _, expr := range []string{"Debug: boot.Debug", "Limit: out.Storage.Capacity", read} {
			if !strings.Contains(string(code), expr) {
				t.Errorf("missing %q in %s", expr, code)
			}
		}
	}
	featureSource(t, root, "consumer", "", "Duplicate int")
	_, err = planFeatures(root, []buildmanifest.Plugin{feature, service})
	if err == nil || !strings.Contains(err.Error(), "duplicate providers") {
		t.Fatalf("accepted conflicting outputs: %v", err)
	}
}

func TestFeatureCannotConsumePrivateServiceOption(t *testing.T) {
	root := featureFixture(t)
	service := buildmanifest.Plugin{Name: "base", Server: true, Service: true, Inputs: true}
	fixture(t, root, "plugins/base/options.go", "package example\ntype Options = string")
	featureSource(t, root, "base", "Settings Options", "")
	featureSource(t, root, "reader", "Leaked string", "")
	_, err := planFeatures(root, []buildmanifest.Plugin{service, selectedFeature("reader")})
	if err == nil || !strings.Contains(err.Error(), "missing provider") {
		t.Fatalf("exposed a service option to a feature: %v", err)
	}
}

func TestManifestDependenciesRespectRegistrationPhases(t *testing.T) {
	root := featureFixture(t)
	for _, name := range []string{"storage", "runtime", "feature"} {
		featureSource(t, root, name, "", "")
	}
	base := buildmanifest.Plugin{Name: "storage", Server: true, Service: true, Requires: []string{"runtime-service"}}
	runtime := buildmanifest.Plugin{Name: "runtime", Server: true, Exports: []string{"runtime-service"}}
	feature := selectedFeature("feature")
	requireLaterError := func(declarations ...buildmanifest.Plugin) {
		t.Helper()
		_, err := planFeatures(root, declarations)
		if err == nil || !strings.Contains(err.Error(), "later registration phase") {
			t.Fatalf("expected phase conflict, got %v", err)
		}
	}
	requireLaterError(base, runtime)
	runtime.Optional = []string{"feature"}
	requireLaterError(runtime, feature)
	base.Requires = nil
	base.Imports = []string{"runtime"}
	if _, err := planFeatures(root, []buildmanifest.Plugin{base, runtime}); err != nil {
		t.Fatalf("an import or absent optional capability blocked assembly: %v", err)
	}
}

func TestRegistrationFieldCollision(t *testing.T) {
	root := featureFixture(t)
	first := buildmanifest.Plugin{Name: "client2", Server: true}
	second := buildmanifest.Plugin{Name: "client-2", Server: true, Service: true}
	featureSource(t, root, first.Name, "", "")
	featureSource(t, root, second.Name, "", "")
	_, err := planFeatures(root, []buildmanifest.Plugin{first, second})
	if err == nil || !strings.Contains(err.Error(), "same field Client2") {
		t.Fatalf("ambiguous generated selector: %v", err)
	}
}

func TestBootstrapFieldsArePrivate(t *testing.T) {
	root := featureFixture(t)
	fixture(t, root, "cmd/grasp/config/io.go", "package config\ntype Bootstrap struct { Database *string `plugin:\"storage\"`; Name *string `plugin:\"client\"`; Port int `cap:\"listen\" plugin:\"client\"` }")
	storage := buildmanifest.Plugin{Name: "storage", Server: true, Service: true}
	client := buildmanifest.Plugin{Name: "client", Server: true}
	featureSource(t, root, "storage", "DB *string", "")
	featureSource(t, root, "client", "Name *string; Port int `cap:\"listen\"`", "")
	featureSource(t, root, "extra", "DB *string `optional:\"true\"`", "")
	plugins := []buildmanifest.Plugin{storage, client, selectedFeature("extra")}
	plan, err := planFeatures(root, plugins)
	if err != nil {
		t.Fatal(err)
	}
	if plan.services["storage"].inputs[0].expr != "boot.Database" || plan.runtime["client"].inputs[0].expr != "boot.Name" || plan.selected["extra"].inputs[0].expr != "nil" {
		t.Fatal("bootstrap settings leaked between plugins")
	}
	for _, field := range []string{"Database *string", "Port int `cap:\"listen\"`"} {
		featureSource(t, root, "extra", field, "")
		if _, err := planFeatures(root, plugins); err == nil || !strings.Contains(err.Error(), "missing provider") {
			t.Fatalf("accepted private field %s: %v", field, err)
		}
	}
}

func TestPluginCannotImportHostConfiguration(t *testing.T) {
	for _, relay := range []bool{false, true} {
		root := featureFixture(t)
		featureSource(t, root, "reader", "", "")
		path := modulePath + "cmd/grasp/config"
		if relay {
			fixture(t, root, "plugins/reader/helper/config.go", "package helper\nimport _ \""+path+"\"\n")
			path = modulePath + "plugins/reader/helper"
		}
		fixture(t, root, "plugins/reader/config.go", "package example\nimport _ \""+path+"\"\n")
		if _, err := planFeatures(root, []buildmanifest.Plugin{selectedFeature("reader")}); err == nil || !strings.Contains(err.Error(), "cannot import cmd/grasp/config") {
			t.Fatalf("accepted a host configuration import (relay=%t): %v", relay, err)
		}
	}
}
