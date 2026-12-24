package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/buildmanifest"
)

func featureFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	fixture(t, root, "go.mod", "module github.com/cocofhu/grasp\n\ngo 1.26.0\n")
	registry, err := os.ReadFile("../../kernel/registry/registry.go")
	if err != nil {
		t.Fatal(err)
	}
	fixture(t, root, "kernel/registry/registry.go", string(registry))
	fixture(t, root, "kernel/registry/fixture.go", `package registry
 type Env struct{}
 type Host struct{}
 func (*Host) Assemble(f func()error) error { return f() }
 func Register[I,O any](_ *Host,_ string,in I,build func(Env,I)(O,error))(O,error){return build(Env{},in)}
 `)
	fixture(t, root, "cmd/grasp/config/io.go", `package config
 type Bootstrap struct{}
 `)
	return root
}

func featureSource(t *testing.T, root, id, inputs, outputs string) {
	t.Helper()
	fixture(t, root, "plugins/"+id+"/plugin.go", fmt.Sprintf(`package example
 import "github.com/cocofhu/grasp/kernel/registry"
 type Inputs struct{%s}
 type Outputs struct{%s}
 func Register(registry.Env,Inputs)(Outputs,error){return Outputs{},nil}
 `, inputs, outputs))
}

func selectedFeature(name string) buildmanifest.Plugin {
	return buildmanifest.Plugin{Name: name, Server: true, Extension: true, Exports: []string{name}}
}

func TestGeneratedBindingsCompileAndRun(t *testing.T) {
	root := featureFixture(t)
	fixture(t, root, "plugins/a/plugin.go", `package a
 import "github.com/cocofhu/grasp/kernel/registry"
 type Inputs struct{}
 type Alias = int
 type Outputs struct{ Count Alias; Writer *writer `+"`cap:\"destination\"`"+` }
 type writer struct{}
 func(*writer) Write(){}
 func Register(registry.Env,Inputs)(Outputs,error){return Outputs{42,&writer{}},nil}
 `)
	fixture(t, root, "plugins/b/plugin.go", `package b
 import ("github.com/cocofhu/grasp/kernel/registry";"errors")
 type Consumer interface{Write()}
 type Inputs struct{
  Number int
  Sink Consumer `+"`cap:\"destination\"`"+`
  Absent Consumer `+"`optional:\"true\"`"+`
 }
 type Outputs struct{}
 func Register(_ registry.Env,in Inputs)(Outputs,error){
  if in.Number!=42||in.Sink==nil||in.Absent!=nil{return Outputs{},errors.New("wrong injection")}
  return Outputs{},nil
 }
 `)
	featureSource(t, root, "unselected", "", "Count int")
	plan, err := planFeatures(root, []buildmanifest.Plugin{selectedFeature("b"), selectedFeature("a")})
	if err != nil {
		t.Fatal(err)
	}
	if plan.order[0].Name != "a" {
		t.Fatal("consumer runs before provider")
	}
	checkGenerated(t, root, plan)
}

func checkGenerated(t *testing.T, root string, plan *featurePlan) {
	t.Helper()
	checkAssembly(t, root, plan, "")
}

func checkAssembly(t *testing.T, root string, plan *featurePlan, want string) {
	t.Helper()
	generated, err := renderGo("main", plan)
	if err != nil {
		t.Fatal(err)
	}
	fixture(t, root, "cmd/grasp/plugins_gen.go", string(generated))
	fixture(t, root, "cmd/grasp/main_test.go", `package main
 import (
  "testing"
  "strings"
  "github.com/cocofhu/grasp/kernel/registry"
  "github.com/cocofhu/grasp/cmd/grasp/config"
 )
 type services struct{}
 func TestAssembly(t *testing.T){
  err:=loadFeatures(&registry.Host{},config.Bootstrap{},services{},runtimePlugins{})
  want:=`+fmt.Sprintf("%q", want)+`
  if want==""&&err!=nil||want!=""&&(err==nil||!strings.Contains(err.Error(),want)){t.Fatal(err)}
 }
 `)
	cmd := exec.Command("go", "test", "./cmd/grasp")
	cmd.Dir = root
	if data, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generated product: %v\n%s\n%s", err, data, generated)
	}
}

func TestRejectNilBeforeConsumerRuns(t *testing.T) {
	root := featureFixture(t)
	featureSource(t, root, "source", "", "Reader *int")
	featureSource(t, root, "sink", "Reader *int", "")
	plan, err := planFeatures(root, []buildmanifest.Plugin{selectedFeature("sink"), selectedFeature("source")})
	if err != nil {
		t.Fatal(err)
	}
	checkAssembly(t, root, plan, "source.Outputs.Reader is nil")
}

func TestFeatureGraphErrors(t *testing.T) {
	for _, tc := range []struct{ name, need, provide, other, diagnostic string }{
		{"missing", "Value int", "", "", "missing provider"},
		{"duplicate", "", "First int", "Second int", "duplicate providers"},
		{"wrong name", "Value int `cap:\"right\"`", "Value int `cap:\"left\"`", "", "missing provider"},
		{"wrong type", "Value int `cap:\"limit\"`", "Value string `cap:\"limit\"`", "", "supplies string"},
		{"optional mismatch", "Value *int `cap:\"one\" optional:\"true\"`", "Value string `cap:\"one\"`", "", "supplies string"},
		{"invalid optional", "Value int `optional:\"true\"`", "", "", "optional input"},
		{"self cycle", "Value int", "", "Second int", "dependency cycle"},
		{"hidden output", "", "secret int", "", "exported"},
		{"invalid parts", "Items string `parts:\"true\"`", "", "", "parts slice"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := featureFixture(t)
			featureSource(t, root, "consumer", tc.need, tc.other)
			featureSource(t, root, "provider", "", tc.provide)
			_, err := planFeatures(root, []buildmanifest.Plugin{selectedFeature("consumer"), selectedFeature("provider")})
			if err == nil || !strings.Contains(err.Error(), tc.diagnostic) {
				t.Fatalf("want %q, got %v", tc.diagnostic, err)
			}
		})
	}
}

func TestBindingsAndManifestShareACycleCheck(t *testing.T) {
	root := featureFixture(t)
	featureSource(t, root, "a", "Value int", "")
	featureSource(t, root, "b", "", "Value int")
	a, b := selectedFeature("a"), selectedFeature("b")
	b.Requires = []string{"a"}
	_, err := planFeatures(root, []buildmanifest.Plugin{a, b})
	if err == nil || !strings.Contains(err.Error(), "a -> b -> a") {
		t.Fatal(err)
	}
}

func TestFeatureEntryContract(t *testing.T) {
	root := featureFixture(t)
	decl := selectedFeature("a")
	featureSource(t, root, "a", "", "")
	plan, err := planFeatures(root, []buildmanifest.Plugin{decl})
	if err != nil {
		t.Fatal(err)
	}
	checkGenerated(t, root, plan)
	file := filepath.Join(root, "plugins/a/plugin.go")
	if err := os.Rename(file, filepath.Join(root, "plugins/a/other.go")); err != nil {
		t.Fatal(err)
	}
	if _, err := planFeatures(root, []buildmanifest.Plugin{decl}); err == nil || !strings.Contains(err.Error(), "plugin.go") {
		t.Fatal(err)
	}
	fixture(t, root, "plugins/a/other.go", "package example")
	fixture(t, root, "plugins/a/plugin.go", "package example\ntype Inputs struct{}\ntype Outputs struct{}\nfunc Register(Inputs) error {return nil}")
	if _, err := planFeatures(root, []buildmanifest.Plugin{decl}); err == nil || !strings.Contains(err.Error(), "signature") {
		t.Fatal(err)
	}
}
