package main

import (
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/buildmanifest"
)

func TestServiceBindings(t *testing.T) {
	root := featureFixture(t)
	fixture(t, root, "plugins/sink/plugin.go", `package sink
 type Listener interface{Watch()}
 type Inputs struct{ Events Listener `+"`cap:\"events\" optional:\"true\"`"+` }
 func New(in Inputs){}
 `)
	fixture(t, root, "plugins/source/plugin.go", `package source
 type Service struct{}
 func (*Service) Watch(){}
 type Outputs struct{ Events *Service `+"`cap:\"events\"`"+` }
 func (s *Service) Outputs() Outputs{return Outputs{Events:s}}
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
	if plan.order[0].Name != "source" || !strings.Contains(string(code), "Events: out.SourceOutputs.Events") || !strings.Contains(string(code), `return instance.Close, errors.New("source.Outputs.Events is nil")`) {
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

func TestServiceContracts(t *testing.T) {
	for _, tc := range []struct{ code, diagnostic string }{
		{"type Inputs struct{};func New(int){}", "last parameter"},
		{"type Outputs struct{};type Service struct{};func (*Service) Outputs() int{return 0}", "Outputs() Outputs"},
		{"type Inputs struct{Items []string `parts:\"true\"`};func New(Inputs){}", "only feature roots"},
	} {
		root := featureFixture(t)
		fixture(t, root, "plugins/svc/plugin.go", "package svc\n"+tc.code)
		_, err := planFeatures(root, []buildmanifest.Plugin{{Name: "svc", Server: true, Service: true}})
		if err == nil || !strings.Contains(err.Error(), tc.diagnostic) {
			t.Errorf("expected %q, got %v", tc.diagnostic, err)
		}
	}
}
