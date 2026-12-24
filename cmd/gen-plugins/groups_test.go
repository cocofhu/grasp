package main

import (
	"fmt"
	"os/exec"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/buildmanifest"
)

// A group never imports the providers from the consumer, nor does the
// composition root need to name the consumer's private interface.
func TestCompiledGroups(t *testing.T) {
	root := featureFixture(t)
	group := " `group:\"listeners\"`"
	for _, name := range []string{"first", "second", "excluded"} {
		fixture(t, root, "plugins/"+name+"/plugin.go", fmt.Sprintf(`package listener
import "github.com/cocofhu/grasp/kernel/registry"
type Inputs struct{}
type item struct{}
func (*item) Name() string {return %q}
type Outputs struct{ Value *item %s }
func Register(registry.Env,Inputs)(Outputs,error){return Outputs{&item{}},nil}
`, name, group))
	}
	consumer := selectedFeature("consumer")
	for _, want := range []string{"", "second", "second first", "first second"} {
		t.Run("selected_"+want, func(t *testing.T) {
			fixture(t, root, "plugins/consumer/plugin.go", fmt.Sprintf(`package consumer
import ("github.com/cocofhu/grasp/kernel/registry";"errors";"strings")
type listener interface{Name() string}
type list []listener
type Inputs struct{
 List list %[1]s
 Copy []listener %[1]s
}
type Outputs struct{}
type Bindings struct{ Late []listener %[1]s }
func check(all []listener)error{
 var names []string
 for _,item:=range all{names=append(names,item.Name())}
 if strings.Join(names," ")!=%[2]q{return errors.New("wrong order or selection")}
 return nil
}
func Register(_ registry.Env,in Inputs)(Outputs,error){
 if err:=check(in.List);err!=nil{return Outputs{},err}
 if len(in.List)>0{
  if in.List[0]!=in.Copy[0]{return Outputs{},errors.New("not shared")}
  in.List[0]=nil
 }
 return Outputs{},check(in.Copy)
}
func(Outputs)Connect(in Bindings)error{return check(in.Late)}
`, group, want))
			plugins := []buildmanifest.Plugin{consumer}
			for n := range strings.FieldsSeq(want) {
				plugins = append(plugins, selectedFeature(n))
			}
			plan, err := planFeatures(root, plugins)
			if err != nil {
				t.Fatal(err)
			}
			if plan.order[len(plan.order)-1].Name != "consumer" {
				t.Fatal("group did not order constructors")
			}
			checkGenerated(t, root, plan)
		})
	}
}

func TestGroupBoundaries(t *testing.T) {
	const group = " `group:\"listeners\"`"
	for _, tc := range []struct{ name, in, out, diagnostic string }{
		{"single cannot consume group", "Value int", "Event int" + group, "missing provider"},
		{"tag conflict", "List []int `cap:\"a\" group:\"listeners\"`", "", "invalid group"},
		{"optional", "List []int `optional:\"true\" group:\"listeners\"`", "", "invalid group"},
		{"parts", "List []int `parts:\"true\" group:\"listeners\"`", "", "invalid group"},
		{"empty group", "List []int `group:\"\"`", "", "invalid group"},
		{"wrong collection", "List int" + group, "Event int" + group, "requires a slice"},
		{"one incompatible item", "List []int" + group, "Event string" + group, "supplies string"},
		{"duplicate owner", "List []int" + group, "Event int" + group + "; Extra int" + group, "duplicate group"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := featureFixture(t)
			featureSource(t, root, "consumer", tc.in, "")
			featureSource(t, root, "a", "", "Item int"+group)
			featureSource(t, root, "b", "", tc.out)
			_, err := planFeatures(root, []buildmanifest.Plugin{selectedFeature("consumer"), selectedFeature("a"), selectedFeature("b")})
			if err == nil || !strings.Contains(err.Error(), tc.diagnostic) {
				t.Fatalf("want %q, got %v", tc.diagnostic, err)
			}
		})
	}
}

func TestGroupPhases(t *testing.T) {
	root := featureFixture(t)
	const g = " `group:\"readers\"`"
	base := buildmanifest.Plugin{Name: "base", Server: true, Service: true}
	svc := buildmanifest.Plugin{Name: "reader", Server: true, Service: true}
	server := buildmanifest.Plugin{Name: "server", Server: true}
	ext := selectedFeature("extra")
	featureSource(t, root, "reader", "", "Item int"+g)
	featureSource(t, root, "base", "List []int"+g, "")
	featureSource(t, root, "server", "List []int"+g, "")
	featureSource(t, root, "extra", "", "Item int"+g)
	plan, err := planFeatures(root, []buildmanifest.Plugin{base, server, svc})
	if err != nil {
		t.Fatal(err)
	}
	code, err := renderServices(plan)
	if err != nil || !strings.Contains(string(code), "append(pluginBase.Inputs{}.List, out.Reader.Item)") {
		t.Fatalf("service group: %v\n%s", err, code)
	}
	code, err = renderGo("main", plan)
	if err != nil || !strings.Contains(string(code), "append(pluginServer.Inputs{}.List, out.Reader.Item)") {
		t.Fatalf("runtime group: %v\n%s", err, code)
	}
	for _, consumer := range []buildmanifest.Plugin{base, server} {
		_, err := planFeatures(root, []buildmanifest.Plugin{consumer, svc, ext})
		if err == nil || !strings.Contains(err.Error(), "later output plugins/extra.Outputs.Item") {
			t.Fatalf("partial group: %v", err)
		}
	}
	featureSource(t, root, "base", "", "")
	fixture(t, root, "plugins/base/connect.go", "package example\ntype Bindings struct{Readers []int"+g+"}\nfunc(Outputs) Connect(Bindings)error{return nil}")
	plan, err = planFeatures(root, []buildmanifest.Plugin{base, svc, ext})
	if err != nil {
		t.Fatal(err)
	}
	code, err = renderGo("main", plan)
	if err != nil || !strings.Contains(string(code), "append(pluginBase.Bindings{}.Readers, out.Reader.Item, feature_extraOut.Item)") {
		t.Fatalf("late group: %v\n%s", err, code)
	}
}

func TestGroupCycleAndNil(t *testing.T) {
	root := featureFixture(t)
	const g = " `group:\"readers\"`"
	featureSource(t, root, "a", "List []*int"+g, "Count int")
	featureSource(t, root, "b", "Count int", "Value *int"+g)
	all := []buildmanifest.Plugin{selectedFeature("a"), selectedFeature("b")}
	if _, err := planFeatures(root, all); err == nil || !strings.Contains(err.Error(), "dependency cycle") {
		t.Fatalf("missing group cycle: %v", err)
	}
	featureSource(t, root, "b", "", "Value *int"+g)
	plan, err := planFeatures(root, all)
	if err != nil {
		t.Fatal(err)
	}
	checkAssembly(t, root, plan, "b.Outputs.Value is nil")
}

// Rendering the test harness first must not replace real node outputs in main.
func TestGroupsAcrossBothAssemblyRoots(t *testing.T) {
	root := featureFixture(t)
	const group = " `group:\"listeners\"`"
	featureSource(t, root, "base", "", "Value int"+group)
	for name, value := range map[string]int{"node": 2, "extension": 3} {
		fixture(t, root, "plugins/"+name+"/plugin.go", fmt.Sprintf(`package example
 import "github.com/cocofhu/grasp/kernel/registry"
 type Inputs struct{}
 type Outputs struct{ Value int %s }
 func Register(registry.Env,Inputs)(Outputs,error){return Outputs{%d},nil}
`, group, value))
	}
	fixture(t, root, "plugins/client/plugin.go", fmt.Sprintf(`package client
 import ("github.com/cocofhu/grasp/kernel/registry";"fmt";"slices")
 type values []int
 type Inputs struct{ List values %s }
 type Outputs struct{}
 func Register(_ registry.Env,in Inputs)(Outputs,error){
  if !slices.Equal(in.List,values{1,2,3}){return Outputs{},fmt.Errorf("unexpected group %%v",in.List)}
  in.List[1]=0
  return Outputs{},nil
 }
`, group))
	plan, err := planFeatures(root, []buildmanifest.Plugin{
		{Name: "base", Server: true, Service: true}, {Name: "node", Server: true}, selectedFeature("client"), selectedFeature("extension"),
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ pkg, path, setup string }{
		{pluginTestPackage, "internal/plugintest", `
 type runtimePlugins struct{ inputs NodeInputs }
 func TestAssembly(t *testing.T){
  var out services
  out.Base.Value=1
  var result runtimePlugins
  result.inputs.For_feature_client.List=[]int{2}
  if err:=loadFeatures(&registry.Host{},config.Bootstrap{},out,result);err!=nil{t.Fatal(err)}
  if result.inputs.For_feature_client.List[0]!=2{t.Fatal("fixture mutated")}
 }
`},
		{"main", "cmd/grasp", `
 import base "github.com/cocofhu/grasp/plugins/base"
 type services struct{Base base.Outputs}
 func TestAssembly(t *testing.T){
  host:=&registry.Host{}
  var out services
  out.Base.Value=1
  result,err:=loadRuntime(host,config.Bootstrap{},out)
  if err!=nil{t.Fatal(err)}
  if err:=loadFeatures(host,config.Bootstrap{},out,result);err!=nil{t.Fatal(err)}
 }
`},
	} {
		code, err := renderGo(tc.pkg, plan)
		if err != nil {
			t.Fatal(err)
		}
		fixture(t, root, tc.path+"/plugins_gen.go", string(code))
		fixture(t, root, tc.path+"/assembly_test.go", "package "+tc.pkg+`
 import ("testing";"github.com/cocofhu/grasp/kernel/registry";"github.com/cocofhu/grasp/cmd/grasp/config")
`+tc.setup)
	}
	cmd := exec.Command("go", "test", "./cmd/grasp", "./internal/plugintest")
	cmd.Dir = root
	if data, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("assembly: %v\n%s", err, data)
	}
}

func TestRejectTypedNilGroupMember(t *testing.T) {
	root := featureFixture(t)
	const group = " `group:\"listeners\"`"
	fixture(t, root, "plugins/source/plugin.go", fmt.Sprintf(`package source
 import "github.com/cocofhu/grasp/kernel/registry"
 type Inputs struct{}
 type Outputs struct{Value any %s}
 func Register(registry.Env,Inputs)(Outputs,error){return Outputs{(*int)(nil)},nil}
`, group))
	featureSource(t, root, "consumer", "List []any"+group, "")
	plan, err := planFeatures(root, []buildmanifest.Plugin{selectedFeature("consumer"), selectedFeature("source")})
	if err != nil {
		t.Fatal(err)
	}
	checkAssembly(t, root, plan, "source.Outputs.Value is nil")
}

func TestGroupsFollowTypedDependencies(t *testing.T) {
	root := featureFixture(t)
	const tag = " `group:\"listeners\"`"
	featureSource(t, root, "a", "AfterB bool", "A int"+tag)
	featureSource(t, root, "b", "", "Ready bool; B int"+tag)
	featureSource(t, root, "client", "List []int"+tag, "")
	fixture(t, root, "plugins/client/late.go", "package example\ntype Bindings struct{ All []int"+tag+" }\nfunc(Outputs) Connect(Bindings) error{return nil}")
	plan, err := planFeatures(root, []buildmanifest.Plugin{selectedFeature("a"), selectedFeature("b"), selectedFeature("client")})
	if err != nil {
		t.Fatal(err)
	}
	if plan.order[0].Name != "b" {
		t.Fatal("typed dependency did not move b before a")
	}
	for _, pkg := range []string{"main", pluginTestPackage} {
		src, err := renderGo(pkg, plan)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Count(string(src), "feature_bOut.B, feature_aOut.A") != 2 {
			t.Fatalf("constructor and Connect groups must both follow b, a in %s:\n%s", pkg, src)
		}
	}
	checkGenerated(t, root, plan)
}
