package router

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"gopkg.in/yaml.v3"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/buildmanifest"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/openapi"
	"github.com/cocofhu/grasp/internal/plugintest"
	"github.com/cocofhu/grasp/plugins/http/handlers"
	"github.com/cocofhu/grasp/plugins/http/mount"
	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
	projects "github.com/cocofhu/grasp/plugins/projects/workspaces"
	"github.com/cocofhu/grasp/plugins/storage/database"
	"github.com/cocofhu/grasp/plugins/storage/settings"
)

func newPlatform(h *handlers.Handlers, trustedProxies []string) *gin.Engine {
	return RouteInputs{}.platform(h, trustedProxies)
}

func installPicker(t *testing.T, h *handlers.Handlers, db *gorm.DB) {
	t.Helper()
	if picker := plugintest.Assemble(t, db).PageHarness; picker != nil {
		if err := h.InstallPageHarness(*picker); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRoutesContract(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "routes.db"))
	if err != nil {
		t.Fatal(err)
	}
	checkPublicRoutes(t, db)
}

func TestPublicRoutesPostgres(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cfg := settings.DatabaseConfig{Driver: settings.DatabaseDriverPostgres, DSN: databasetest.PostgresDSN(t)}
	t.Setenv("GRASP_TEST_S3", databasetest.S3Server(t).Endpoint)
	db, err := databasetest.OpenWithFiles(cfg, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	checkPublicRoutes(t, db)
}

func checkPublicRoutes(t *testing.T, db *gorm.DB) {
	t.Helper()
	h := &handlers.Handlers{Projects: projects.New(db, nil, nil, nil), Auth: &auth.HTTP{}}
	installPicker(t, h, db)
	routes := newPlatform(h, nil).Routes()
	checkAccessPolicies(t, routes)

	prefixes := routeContractPrefixes(t)
	contract, err := openapi.Repository("../../..")
	if err != nil {
		t.Fatalf("openapi: %v", err)
	}
	operations := contract.Operations
	// Check the complete contract before filtering routes for optional plugins.
	for _, prefix := range unusedRoutePrefixes(operations, prefixes) {
		t.Errorf("module %s declares an unused route prefix %q", prefixes[prefix], prefix)
	}
	var allowlist map[string]string
	if err := json.Unmarshal(readContractFile(t, "route_allowlist.json"), &allowlist); err != nil {
		t.Fatalf("route_allowlist.json: %v", err)
	}
	if allowlist == nil {
		t.Fatal("route_allowlist.json must be a JSON object")
	}
	// Compare every optional contribution against both the public contract
	// and the actual Gin table, including routes owned by another OpenAPI tag.
	owners, err := openapi.RepositoryPlugins("../../..")
	if err != nil {
		t.Fatal(err)
	}
	checkRouteOwners(t, owners, h)
	checkOptionalOperations(t, routes, owners, operations)
	for _, problem := range routeContractProblems(routes, prefixes, operations, allowlist) {
		t.Error(problem)
	}
	t.Logf("%d Gin routes, %d route prefixes, %d OpenAPI operations, %d allowlist entries",
		len(routes), len(prefixes), len(operations), len(allowlist))
}

func checkOptionalOperations(t *testing.T, routes gin.RoutesInfo, owners []buildmanifest.Plugin, operations map[string][]string) {
	t.Helper()
	mounted := map[string]bool{}
	for _, r := range routes {
		mounted[r.Method+" "+r.Path] = true
	}
	for _, owner := range owners {
		for _, route := range owner.Routes {
			active := plugintest.Selected(owner.Name)
			if strings.Contains(route, "/embed") {
				active = active && plugintest.Selected("web") && plugintest.Selected("page-harness")
			}
			if route == "GET /mcp/sessions/:sessionId/references/:refId" {
				active = plugintest.Selected("reference/artifact")
			}
			method, path, _ := strings.Cut(route, " ")
			_, normalized := ginRoutePaths(path)
			key := method + " " + normalized
			if _, ok := operations[key]; !ok {
				t.Errorf("missing OpenAPI operation %s from %s", key, owner.Name)
			}
			if mounted[route] != active {
				t.Errorf("%s: %s mounted=%t selected=%t", owner.Name, route, mounted[route], active)
			}
			if !active {
				delete(operations, key)
			}
		}
	}
}

func routeContractPrefixes(t *testing.T) map[string]string {
	t.Helper()
	manifest, err := buildmanifest.ReadArchitecture(os.DirFS("../../.."))
	if err != nil {
		t.Fatal(err)
	}
	prefixes := make(map[string]string)
	for _, owner := range slices.Sorted(maps.Keys(manifest.Modules)) {
		for _, prefix := range manifest.Modules[owner].Routes {
			shape, _ := ginRoutePaths(prefix)
			if other, ok := prefixes[shape]; ok {
				t.Fatalf("route prefix %q in %s duplicates a prefix in %s", prefix, owner, other)
			}
			prefixes[shape] = owner
		}
	}
	return prefixes
}

var openAPIPathParameter = regexp.MustCompile(`\{[^{}/]+\}`)

// Separate engines reveal a misplaced route even when both plugins are selected.
func checkRouteOwners(t *testing.T, owners []buildmanifest.Plugin, h *handlers.Handlers) {
	t.Helper()
	engines := make(map[string]*gin.Engine)
	mountRoutes(func(name string) mount.Groups {
		r := gin.New()
		engines[name] = r
		api := r.Group("/api")
		g := mount.Groups{Public: r, API: api, Conversation: api.Group("/conversations/:id")}
		if embedEnabled {
			g.Drawer = h.Embed
			g.Embed = r.Group("/embed-api/conversations/:sessionId")
		}
		return g
	}, h, RouteInputs{})
	for _, owner := range owners {
		if !owner.Mount || !plugintest.Selected(owner.Name) {
			continue
		}
		r := engines[owner.Name]
		if r == nil {
			t.Errorf("%s has no route mount", owner.Name)
			continue
		}
		// The platform still installs shared transport and authentication routes.
		// The combined contract checks coverage of every manifest entry above.
		for _, route := range r.Routes() {
			key := route.Method + " " + route.Path
			if !slices.Contains(owner.Routes, key) {
				t.Errorf("%s mounted %s without declaring it in plugin.yaml", owner.Name, key)
			}
		}
	}
}

func readContractFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// The owner lookup compares route shapes. The OpenAPI key preserves parameter
// names and trailing slashes, including the name of a terminal Gin catch-all.
func ginRoutePaths(path string) (shape, normalized string) {
	segments := strings.Split(path, "/")
	canonical := slices.Clone(segments)
	for i, segment := range segments {
		if at := strings.IndexAny(segment, ":*"); at >= 0 {
			canonical[i] = segment[:at] + "{" + segment[at+1:] + "}"
			segments[i] = segment[:at+1]
		}
	}
	return strings.Join(segments, "/"), strings.Join(canonical, "/")
}

func routeOwner(shape string, prefixes map[string]string) string {
	return prefixes[matchingPrefix(shape, prefixes)]
}

// A parent prefix that is shadowed by more specific prefixes is unused.
func unusedRoutePrefixes(operations map[string][]string, prefixes map[string]string) []string {
	unused := maps.Clone(prefixes)
	for key := range operations {
		_, path, _ := strings.Cut(key, " ")
		shape := openAPIPathParameter.ReplaceAllString(path, ":")
		delete(unused, matchingPrefix(shape, prefixes))
	}
	return slices.Sorted(maps.Keys(unused))
}

func TestUnusedRoutePrefixes(t *testing.T) {
	prefixes := map[string]string{"/api/items": "catalog", "/api/items/:/history": "history", "/api/items/:/archive": "catalog", "/api/items/:/archive/all": "catalog"}
	operations := map[string][]string{"GET /api/items/{id}/history": {"history"}, "PUT /api/items/{id}/archive/all": {"catalog"}}
	if got, want := unusedRoutePrefixes(operations, prefixes), []string{"/api/items", "/api/items/:/archive"}; !slices.Equal(got, want) {
		t.Fatalf("unused prefixes = %v, want %v", got, want)
	}
}

func matchingPrefix(shape string, prefixes map[string]string) string {
	for shape != "" {
		if prefixes[shape] != "" {
			return shape
		}
		shape = shape[:strings.LastIndexByte(shape, '/')]
	}
	return ""
}

func openAPIOperations(data []byte) (map[string][]string, error) {
	var doc map[string]any
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	return openapi.Operations(doc)
}

func routeContractProblems(routes gin.RoutesInfo, prefixes map[string]string, operations map[string][]string, allowlist map[string]string) []string {
	live := make(map[string]bool)
	var problems []string
	for _, route := range routes {
		shape, path := ginRoutePaths(route.Path)
		key := route.Method + " " + path
		if live[key] {
			problems = append(problems, fmt.Sprintf("%s: duplicate normalized Gin operation", key))
		}
		live[key] = true

		owner := routeOwner(shape, prefixes)
		if owner == "" {
			problems = append(problems, fmt.Sprintf("%s: assign a route prefix in architecture.json", key))
		}
		tags, documented := operations[key]
		if documented {
			if owner != "" && !slices.Equal(tags, []string{owner}) {
				problems = append(problems, fmt.Sprintf("%s: OpenAPI tags %q must be [%q] for its module", key, tags, owner))
			}
		} else if _, allowed := allowlist[key]; !allowed {
			problems = append(problems, fmt.Sprintf("%s: add an operation to the plugin OpenAPI paths", key))
		}
	}

	for key := range operations {
		if !live[key] {
			problems = append(problems, fmt.Sprintf("%s: OpenAPI operation has no Gin route", key))
		}
	}
	for key, reason := range allowlist {
		if strings.TrimSpace(reason) == "" {
			problems = append(problems, fmt.Sprintf("%s: route_allowlist.json entry needs a reason", key))
		}
		if _, documented := operations[key]; !live[key] || documented {
			problems = append(problems, fmt.Sprintf("%s: remove stale route_allowlist.json entry", key))
		}
	}
	slices.Sort(problems)
	return problems
}

func TestOpenAPIOperationServers(t *testing.T) {
	const spec = `
servers:
  - url: https://grasp.example.test/{base}
    variables:
      base: {default: api}
paths:
  /sessions/{id}:
    get: {tags: [conversation]}
  /v1/artifacts/:
    servers: [{url: /}, {url: 'https://grasp.example.test/'}]
    get: {tags: [artifact]}
    head:
      servers: [{url: /download/}]
      tags: [artifact]
`
	got, err := openAPIOperations([]byte(spec))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{
		"GET /api/sessions/{id}":       {"conversation"},
		"GET /v1/artifacts/":           {"artifact"},
		"HEAD /download/v1/artifacts/": {"artifact"},
	}
	if !maps.EqualFunc(got, want, slices.Equal) {
		t.Errorf("operations %v, want %v", got, want)
	}

	const duplicate = `
servers: [{url: /api}]
paths:
  /sessions:
    get: {tags: [conversation]}
  /api/sessions:
    servers: [{url: /}]
    get: {tags: [conversation]}
`
	if _, err := openAPIOperations([]byte(duplicate)); err == nil || !strings.Contains(err.Error(), "duplicate effective OpenAPI operation GET /api/sessions") {
		t.Errorf("effective path collision: %v", err)
	}
}

func TestRouteContractReportsDrift(t *testing.T) {
	routes := gin.RoutesInfo{
		{Method: http.MethodGet, Path: "/"},
		{Method: http.MethodGet, Path: "/api/sessions/:id/artifacts"},
		{Method: http.MethodPost, Path: "/api/sessions/:id/artifacts"},
		{Method: http.MethodHead, Path: "/assets/*filepath"},
		{Method: http.MethodGet, Path: "/api/sessions-extra"},
	}
	prefixes := map[string]string{
		"/":                         "http",
		"/api/sessions":             "conversation",
		"/api/sessions/:/artifacts": "artifact",
		"/assets/*":                 "http",
	}
	operations := map[string][]string{
		"GET /":                            {"http"},
		"GET /api/sessions/{id}/artifacts": {"conversation"},
		"GET /orphan":                      {"http"},
	}
	allowlist := map[string]string{
		"GET /":                   "already documented",
		"GET /api/sessions-extra": "no matching owner",
		"GET /missing":            "no route",
		"HEAD /assets/{filepath}": " ",
	}
	want := []string{
		"GET /: remove stale route_allowlist.json entry",
		"GET /api/sessions-extra: assign a route prefix in architecture.json",
		`GET /api/sessions/{id}/artifacts: OpenAPI tags ["conversation"] must be ["artifact"] for its module`,
		"GET /missing: remove stale route_allowlist.json entry",
		"GET /orphan: OpenAPI operation has no Gin route",
		"HEAD /assets/{filepath}: route_allowlist.json entry needs a reason",
		"POST /api/sessions/{id}/artifacts: add an operation to the plugin OpenAPI paths",
	}
	got := routeContractProblems(routes, prefixes, operations, allowlist)
	if !slices.Equal(got, want) {
		t.Errorf("got:\n%s\n\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestOpenAPIAdditionalOperations(t *testing.T) {
	const pathItem = `
servers: [{url: /api}]
paths:
  /preview/{port}:
    servers: [{url: /}]
    get: {tags: [preview]}
    x-oai-additionalOperations:
      CONNECT:
        tags: [preview]
`
	operations, err := openAPIOperations([]byte(pathItem))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{
		"GET /preview/{port}":     {"preview"},
		"CONNECT /preview/{port}": {"preview"},
	}
	if !maps.EqualFunc(operations, want, slices.Equal) {
		t.Fatalf("operations %v, want %v", operations, want)
	}

	for _, tc := range []struct {
		name string
		spec string
		want string
	}{
		{
			name: "bare method",
			spec: strings.Replace(pathItem, "    x-oai-additionalOperations:\n      CONNECT:", "    connect:", 1),
			want: "register CONNECT in x-oai-additionalOperations",
		},
		{
			name: "ordinary method duplicated",
			spec: strings.Replace(pathItem, "      CONNECT:", "      GET:", 1),
			want: `unsupported additional OpenAPI method "GET"`,
		},
		{
			name: "lowercase extension method",
			spec: strings.Replace(pathItem, "      CONNECT:", "      connect:", 1),
			want: `unsupported additional OpenAPI method "connect"`,
		},
		{
			name: "non-operation value",
			spec: strings.Replace(pathItem, "      CONNECT:\n        tags: [preview]", "      CONNECT: false", 1),
			want: "CONNECT operation must be an object",
		},
		{
			name: "invalid extension structure",
			spec: strings.Replace(pathItem, "x-oai-additionalOperations:\n      CONNECT:\n        tags: [preview]", "x-oai-additionalOperations: null", 1),
			want: "x-oai-additionalOperations must map methods to operations",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := openAPIOperations([]byte(tc.spec)); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
		})
	}

	routes := gin.RoutesInfo{{Method: http.MethodConnect, Path: "/preview/:port"}}
	prefixes := map[string]string{"/preview/:": "preview"}
	withConnect := map[string][]string{"CONNECT /preview/{port}": {"preview"}}
	if problems := routeContractProblems(routes, prefixes, withConnect, nil); len(problems) != 0 {
		t.Fatalf("CONNECT drift: %v", problems)
	}
	if problems := routeContractProblems(routes, prefixes, withConnect, map[string]string{"CONNECT /preview/{port}": "old exception"}); !slices.Equal(problems, []string{"CONNECT /preview/{port}: remove stale route_allowlist.json entry"}) {
		t.Fatalf("CONNECT exception drift: %v", problems)
	}
}

// Minimal builds may omit optional routes. Every actually mounted method and
// template must have an explicit, reviewed successful-request policy.
func checkAccessPolicies(t *testing.T, routes gin.RoutesInfo) {
	t.Helper()
	var actual []string
	for _, r := range routes {
		actual = append(actual, accessPolicy(r.Method, r.Path)+" "+r.Method+" "+r.Path)
	}
	slices.Sort(actual)
	declared := strings.Split(strings.TrimSpace(string(readContractFile(t, "testdata/access_policy.txt"))), "\n")
	for _, policy := range actual {
		if !slices.Contains(declared, policy) {
			t.Errorf("missing or changed HTTP logging policy %q in testdata/access_policy.txt", policy)
		}
	}
}
