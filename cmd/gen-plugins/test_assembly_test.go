package main

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/buildmanifest"
)

// A fixture must be able to consume a new node plugin's outputs without
// importing that plugin, knowing its output fields or duplicating its types.
func TestNodeInputsAcrossBothRoots(t *testing.T) {
	root := featureFixture(t)
	fixture(t, root, "plugins/node/plugin.go", `package node
import "github.com/cocofhu/grasp/kernel/registry"
type Inputs struct{}
type reader struct{}
func (*reader)Read()int{return 42}
type Outputs struct {
 Value *reader `+"`cap:\"reader\"`"+`
 Count func() int
 Extra *bool `+"`cap:\"extra\"`"+`
 Readers *reader `+"`group:\"readers\"`"+`
}
func Register(registry.Env,Inputs)(Outputs,error){
 return Outputs{&reader{},func()int{return 42},new(bool),&reader{}},nil
}`)
	fixture(t, root, "plugins/client/plugin.go", `package client
import ("github.com/cocofhu/grasp/kernel/registry";"errors")
type reader interface { Read() int }
type Inputs struct {
 Source reader `+"`cap:\"reader\"`"+`
 Extras *bool `+"`cap:\"extra\" optional:\"true\"`"+`
 Parts []int `+"`parts:\"true\"`"+`
 Many []reader `+"`group:\"readers\"`"+`
}
type Outputs struct{}
type Bindings struct { Count func() int }
func (Outputs) Connect(in Bindings) error {
 if in.Count()!=42{return errors.New("client count")}
 return nil
}
func Register(_ registry.Env,in Inputs)(Outputs,error){
 if in.Extras!=nil&&*in.Extras{return Outputs{},errors.New("optional override")}
 if in.Source.Read()!=42||len(in.Parts)!=1||in.Parts[0]!=42||len(in.Many)!=1||in.Many[0].Read()!=42{return Outputs{},errors.New("wrong inputs")}
 return Outputs{},nil
}`)
	fixture(t, root, "plugins/client/parts/source/install.go", `package source
type Inputs struct{ Read func() int }
func Install(in Inputs)([]int,error){return []int{in.Read()},nil}
`)
	featureSource(t, root, "agent-loop", "", "")
	fixture(t, root, "plugins/agent-loop/bind.go", `package example
import "errors"
type Bindings struct { Count func() int }
func (Outputs) Connect(in Bindings) error {
 if in.Count()!=42{return errors.New("wrong count")}
 return nil
}`)
	client := selectedFeature("client")
	client.Parts = []string{"source"}
	plan, err := planFeatures(root, []buildmanifest.Plugin{
		client, {Name: "node", Server: true}, {Name: "agent-loop", Server: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range []struct{ pkg, dir, test string }{
		{pluginTestPackage, "internal/plugintest", nodeInputFixture},
		{"main", "cmd/grasp", nodeInputProduction},
	} {
		src, err := renderGo(target.pkg, plan)
		if err != nil {
			t.Fatal(err)
		}
		if target.pkg == pluginTestPackage && strings.Contains(string(src), "plugins/node") {
			t.Fatalf("test package refers to the node implementation:\n%s", src)
		}
		fixture(t, root, target.dir+"/plugins_gen.go", string(src))
		fixture(t, root, target.dir+"/assembly_test.go", target.test)
	}
	cmd := exec.Command("go", "test", "./cmd/grasp", "./internal/plugintest")
	cmd.Dir = root
	if data, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, data)
	}
}

const nodeInputProduction = `package main
import (
 "testing"
 "github.com/cocofhu/grasp/kernel/registry"
 "github.com/cocofhu/grasp/cmd/grasp/config"
)
type services struct{}
func TestAssembly(t *testing.T){
 boot:=config.Bootstrap{}
 result,err:=loadRuntime(&registry.Host{},boot,services{})
 if err!=nil{t.Fatal(err)}
 if err:=loadFeatures(&registry.Host{},boot,services{},result);err!=nil{t.Fatal(err)}
}
`

const nodeInputFixture = `package plugintest
import (
 "testing"
 "strings"
 "github.com/cocofhu/grasp/kernel/registry"
 "github.com/cocofhu/grasp/cmd/grasp/config"
)
type Bindings struct{ Count func() int }
type runtimePlugins struct{ inputs NodeInputs; bound *Bindings }
func (r runtimePlugins) bind(in Bindings){*r.bound=in}
type fake struct{}
func (*fake) Read()int{return 42}
func TestAssembly(t *testing.T){
 result:=runtimePlugins{bound:&Bindings{}}
 inputs:=&result.inputs
 load:=func()error{return loadFeatures(&registry.Host{},config.Bootstrap{},services{},result)}
 missing:=func(path string){
  t.Helper()
  if err:=load();err==nil||!strings.Contains(err.Error(),path){t.Fatalf("expected %s, got %v",path,err)}
 }
 inputs.applyDefaults("other",&fake{})
 inputs.applyDefaults("reader",42)
 missing("For_feature_client.Source")
 inputs.For_feature_client.Source=(*fake)(nil)
 missing("For_feature_client.Source")
 inputs.For_feature_client.Source=nil
 substitute:=&fake{}
 inputs.applyDefaults("reader",substitute)
 if inputs.For_feature_client.Source!=substitute{t.Fatal("missing named substitute")}
 inputs.applyDefaults("reader",(*fake)(nil))
 if inputs.For_feature_client.Source!=substitute{t.Fatal("substitute overwrote input")}
 inputs.For_feature_client.Many=append(inputs.For_feature_client.Many,(*fake)(nil))
 missing("For_feature_client.Many[0]")
 inputs.For_feature_client.Many[0]=&fake{}
 missing("Bindings_feature_client.Count")
 inputs.Bindings_feature_client.Count=func()int{return 0}
 missing("For_part_client_0_source.Read")
 inputs.For_part_client_0_source.Read=func()int{return 42}
 missing("AgentLoop.Count")
 inputs.AgentLoop.Count=func()int{return 42}
 missing("connect client: client count")
 inputs.Bindings_feature_client.Count=func()int{return 42}
 if err:=load();err!=nil{t.Fatal(err)}
 if result.bound.Count==nil||result.bound.Count()!=42{t.Fatal("missing late binding")}
 extra:=true
 inputs.For_feature_client.Extras=&extra
 missing("optional override")
}
`
