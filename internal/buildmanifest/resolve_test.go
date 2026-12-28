package buildmanifest

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestGraphPreservesOrderAfterResolvingServices(t *testing.T) {
	app := Plugin{Name: "app", Requires: []string{"db", "log"}, Parts: []string{"one", "two"}}
	db := Plugin{Name: "sql", Exports: []string{"db"}, Requires: []string{"log"}}
	log := Plugin{Name: "logger", Exports: []string{"log"}}
	selection := Selection{Parts: map[string][]string{"app": {"two"}}}
	for range 10 {
		got, err := resolve(selection, []Plugin{app, db, log})
		want := app
		want.Parts = []string{"two"}
		if err != nil || !reflect.DeepEqual(got, []Plugin{log, db, want}) {
			t.Fatalf("resolution: %v, %v", got, err)
		}
	}
}
func TestInvalidGraphs(t *testing.T) {
	a := Plugin{Name: "a", Exports: []string{"a"}, Requires: []string{"b"}, Tools: []Tool{{Name: "write", Group: "files"}}, Routes: []string{"GET /items/:id"}}
	b := Plugin{Name: "b", Exports: []string{"b"}}
	pair := []Plugin{a, b}
	for _, tc := range []struct {
		reason    string
		selection Selection
		plugins   []Plugin
	}{
		{"invalid or duplicate schema", Selection{}, []Plugin{{Name: "app", Schemas: []string{"internal/app"}}}},
		{"invalid or duplicate schema", Selection{}, []Plugin{{Name: "app", Schemas: []string{"plugins/other"}}}},
		{"duplicate plugin", Selection{}, []Plugin{a, a}},
		{"a -> missing service", Selection{}, []Plugin{a}},
		{"a -> b -> missing service", Selection{}, []Plugin{a, {Name: "b", Exports: b.Exports, Requires: []string{"c"}}}},
		{"a -> b -> a", Selection{}, []Plugin{a, {Name: "b", Exports: b.Exports, Requires: []string{"a"}}}},
		{"a -> b -> a", Selection{}, []Plugin{a, {Name: "b", Exports: b.Exports, Imports: []string{"a"}}}},
		{"a -> b -> missing imported plugin", Selection{}, []Plugin{a, {Name: "b", Exports: b.Exports, Imports: []string{"c"}}}},
		{"duplicate dependency", Selection{}, []Plugin{{Name: "a", Requires: []string{"b"}, Imports: []string{"b"}}}},
		{"duplicate service", Selection{}, []Plugin{a, {Name: "b", Exports: a.Exports}}},
		{"duplicate tool", Selection{}, []Plugin{a, {Name: "b", Tools: a.Tools}}},
		{"duplicate route", Selection{}, []Plugin{a, {Name: "b", Routes: []string{"GET /items/:other"}}}},
		{"invalid route", Selection{}, []Plugin{{Name: "bad", Routes: []string{"GET /foo/../bar"}}}},
		{"invalid wildcard", Selection{}, []Plugin{{Name: "bad", Routes: []string{"GET /*rest/foo"}}}},
		{"invalid tool", Selection{}, []Plugin{{Name: "bad", Tools: []Tool{{Name: "?", Group: "other"}}}}},
		{"duplicate dependency", Selection{}, []Plugin{{Name: "bad", Requires: []string{"sql", "sql"}}}},
		{"duplicate export", Selection{}, []Plugin{{Name: "bad", Exports: []string{"sql", "sql"}}}},
		{"duplicate part", Selection{}, []Plugin{{Name: "bad", Parts: []string{"a", "a"}}}},
		{"unknown part", Selection{Parts: map[string][]string{"a": {"no"}}}, pair},
		{"missing plugin", Selection{Parts: map[string][]string{"c": {"one"}}}, pair},
		{"empty part", Selection{Parts: map[string][]string{"a": {}}}, pair},
		{"duplicate selected part", Selection{Parts: map[string][]string{"a": {"one", "one"}}}, pair},
		{"unknown build checks", Selection{Checks: "off"}, pair},
	} {
		t.Run(tc.reason, func(t *testing.T) {
			if _, err := resolve(tc.selection, tc.plugins); err == nil || !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("got %v, want %q", err, tc.reason)
			}
		})
	}
}

func TestRepositoryProfiles(t *testing.T) {
	for _, tc := range []struct {
		name               string
		count, tools       int
		web, github, redis bool
	}{
		{"full", 20, 14, true, true, true},
		{"minimal", 13, 8, false, false, false},
		{"headless", 19, 14, false, true, true},
		{"development", 19, 14, true, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			profile, err := Read("../..", "profiles/"+tc.name+".yaml")
			if err != nil {
				t.Fatal(err)
			}
			plugins, err := profile.LoadPlugins("../..")
			if err != nil {
				t.Fatal(err)
			}
			tools := profileToolCount(t, plugins)
			for _, required := range []string{"code-hosting", "agent-loop", "preview", "page-harness", "usage"} {
				if !slices.Contains(profile.Plugins, required) {
					t.Fatalf("missing default plugin %s", required)
				}
			}
			if slices.Contains(profile.Plugins, "ssh-gateway") != (tc.name != "minimal") {
				t.Fatalf("unexpected SSH gateway selection in %s", tc.name)
			}
			if slices.Contains(profile.Plugins, "desktop-browser") != (tc.name != "minimal") {
				t.Fatalf("unexpected desktop selection in %s", tc.name)
			}
			if len(plugins) != tc.count || tools != tc.tools || slices.Contains(profile.Plugins, "web") != tc.web || slices.Contains(profile.Plugins, "redis") != tc.redis || slices.Contains(profile.Parts["reference"], "github") != tc.github {
				t.Fatalf("invalid profile %+v, tools=%d", profile, tools)
			}
		})
	}
}

func TestOptionalServicesAndSeeds(t *testing.T) {
	q := Plugin{Name: "consumer", Exports: []string{"consumer"}, Optional: []string{"signal"}}
	service := Plugin{Name: "cache", Exports: []string{"signal"}}
	if got, err := resolve(Selection{}, []Plugin{q}); err != nil || len(got) != 1 {
		t.Fatal(got, err)
	}
	if got, err := resolve(Selection{}, []Plugin{q, service}); err != nil || got[0].Name != "cache" {
		t.Fatal(got, err)
	}
	service.Requires = []string{"consumer"}
	if _, err := resolve(Selection{}, []Plugin{q, service}); err == nil || !strings.Contains(err.Error(), "consumer -> cache -> consumer") {
		t.Fatal(err)
	}
	q.Requires = []string{"signal"}
	if _, err := resolve(Selection{}, []Plugin{q}); err == nil {
		t.Fatal("duplicate contract")
	}
	if _, err := resolve(Selection{}, []Plugin{{Name: "owner", Seeds: []string{"internal/other"}}}); err == nil {
		t.Fatal("unowned seed")
	}
}

func TestImportedPluginPrecedesCallerWithoutServiceInjection(t *testing.T) {
	resolved, err := resolve(Selection{}, []Plugin{{Name: "application", Imports: []string{"port"}, Service: true}, {Name: "port"}})
	if err != nil || len(resolved) != 2 || resolved[0].Name != "port" || resolved[1].Name != "application" {
		t.Fatalf("import order %v %v", resolved, err)
	}
}

func profileToolCount(t *testing.T, plugins []Plugin) int {
	t.Helper()
	total := 0
	for _, p := range plugins {
		total += len(p.Tools)
		for _, tool := range p.Tools {
			if tool.Preset && (tool.Name == "create_session" || tool.Name == "send_message" || tool.Name == "list_sessions" || tool.Name == "get_messages") {
				t.Fatalf("unsafe default grant %s", tool.Name)
			}
		}
	}
	return total
}

func TestRouteClaimsAgreeWithGin(t *testing.T) {
	for _, pair := range [][2]string{
		{"GET /tree/:id/start", "GET /tree/:name/end"},
		{"GET /tree/*rest", "GET /tree/index"},
		{"GET /tree/*rest", "GET /tree/:name/end"},
		{"GET /tree/:id/start", "GET /tree/:id/end"},
		{"GET /tree/:id", "GET /tree/index"},
		{"GET /tree", "GET /tree/*rest"},
		{"GET /tree/*rest", "POST /tree/index"},
		{"GET /tree/:id", "GET /other/:name"},
		{"GET /tree/v:id/start", "GET /tree/v:name/end"},
		{"GET /tree/v:id/start", "GET /tree/v:id/end"},
	} {
		for range 2 {
			first, second := pair[0], pair[1]
			_, err := resolve(Selection{}, []Plugin{
				{Name: "first", Routes: []string{first}},
				{Name: "second", Routes: []string{second}},
			})
			if rejected := ginRejects(pair); rejected != (err != nil) {
				t.Errorf("%v: Gin rejected=%v, manifest=%v", pair, rejected, err)
			}
			if err != nil {
				for _, want := range []string{"first", "second", first, second} {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("missing %q in diagnostic: %v", want, err)
					}
				}
			}
			pair[0], pair[1] = pair[1], pair[0]
		}
	}
}

func ginRejects(routes [2]string) (rejected bool) {
	engine := gin.New()
	defer func() { rejected = recover() != nil }()
	for _, route := range routes {
		method, path, _ := strings.Cut(route, " ")
		engine.Handle(method, path, func(*gin.Context) {})
	}
	return false
}
