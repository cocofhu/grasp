package router

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"gopkg.in/yaml.v3"

	"github.com/cocofhu/grasp/internal/buildmanifest"
	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/handlers"
	auth "github.com/cocofhu/grasp/internal/identity/httpapi"
	"github.com/cocofhu/grasp/internal/plugintest"
	"github.com/cocofhu/grasp/internal/projects"
)

func TestRoutesContract(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "routes.db"))
	if err != nil {
		t.Fatal(err)
	}
	h := &handlers.Handlers{Projects: projects.New(db, nil, nil, nil), Auth: &auth.HTTP{}, Plugins: plugintest.Host(t, db)}
	routes := newPlatform(h, func() *config.Config { return nil }).Routes()

	var manifest struct {
		Modules map[string]struct {
			Paths  []string `json:"paths"`
			Routes []string `json:"routes"`
		} `json:"modules"`
	}
	modules, err := buildmanifest.ModulesJSON(os.DirFS("../.."), ".")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(modules, &manifest); err != nil {
		t.Fatalf("module manifests: %v", err)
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

	operations, err := openAPIOperations(bundleOpenAPI(t, "../../server/openapi"))
	if err != nil {
		t.Fatalf("openapi: %v", err)
	}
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
	// A module whose only core packages are api packages is implemented by
	// plugins; outside this build's plugin selection it serves no routes.
	selected := make(map[string]bool)
	for _, p := range plugintest.Plugins() {
		selected[p.Name()] = true
	}
	withheld := make(map[string]bool)
	for owner, module := range manifest.Modules {
		absent := false
		for _, path := range module.Paths {
			if name, ok := strings.CutPrefix(path, "plugins/"); ok {
				absent = absent || !selected[strings.Split(name, "/")[0]]
			} else if filepath.Base(path) != "api" {
				absent = false
				break
			}
		}
		withheld[owner] = absent
	}
	for key := range operations {
		_, path, _ := strings.Cut(key, " ")
		if withheld[routeOwner(openAPIPathParameter.ReplaceAllString(path, ":"), prefixes)] {
			delete(operations, key)
		}
	}
	for _, route := range routes {
		if shape, _ := ginRoutePaths(route.Path); withheld[routeOwner(shape, prefixes)] {
			t.Errorf("%s %s: module %s is not in this build's plugin selection", route.Method, route.Path, routeOwner(shape, prefixes))
		}
	}
	for _, problem := range routeContractProblems(routes, prefixes, operations, allowlist) {
		t.Error(problem)
	}
	t.Logf("%d Gin routes, %d route prefixes, %d OpenAPI operations, %d allowlist entries",
		len(routes), len(prefixes), len(operations), len(allowlist))
}

var openAPIPathParameter = regexp.MustCompile(`\{[^{}/]+\}`)

// bundleOpenAPI joins the OpenAPI sources as web/scripts/gen-openapi.mjs and
// .github/scripts/oasdiff.sh do: document.yaml, then every paths/<module>.yaml
// under paths, then components.yaml under components.
func bundleOpenAPI(t *testing.T, dir string) []byte {
	t.Helper()
	if _, err := os.Stat(filepath.Join(dir, "..", "openapi.yaml")); err == nil {
		t.Fatal("server/openapi.yaml is no longer used; edit server/openapi/")
	}
	indent := func(data []byte) string {
		var b strings.Builder
		for _, line := range strings.Split(strings.TrimRight(string(data), "\n"), "\n") {
			if line != "" {
				b.WriteString("  ")
			}
			b.WriteString(line + "\n")
		}
		return b.String()
	}
	out := string(readContractFile(t, filepath.Join(dir, "document.yaml"))) + "paths:\n"
	files, err := filepath.Glob(filepath.Join(dir, "paths", "*.yaml"))
	if err != nil || len(files) == 0 {
		t.Fatalf("OpenAPI path files: %v", err)
	}
	slices.Sort(files)
	for _, file := range files {
		data := readContractFile(t, file)
		checkOpenAPIPathFile(t, file, data)
		out += indent(data)
	}
	return []byte(out + "components:\n" + indent(readContractFile(t, filepath.Join(dir, "components.yaml"))))
}

// checkOpenAPIPathFile requires every operation in paths/<module>.yaml to be
// tagged with that module, so each file holds one module's paths.
func checkOpenAPIPathFile(t *testing.T, file string, data []byte) {
	t.Helper()
	module := strings.TrimSuffix(filepath.Base(file), ".yaml")
	var items map[string]map[string]yaml.Node
	if err := yaml.Unmarshal(data, &items); err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	for path, item := range items {
		nodes, err := pathOperationNodes(item, []string{http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut,
			http.MethodPatch, http.MethodDelete, http.MethodOptions, http.MethodTrace})
		if err != nil || len(nodes) == 0 {
			t.Fatalf("%s: %s: no operations (%v)", file, path, err)
		}
		for method, node := range nodes {
			var operation struct {
				Tags []string `yaml:"tags"`
			}
			if err := node.Decode(&operation); err != nil || !slices.Equal(operation.Tags, []string{module}) {
				t.Errorf("%s: %s %s: tag the operation %q or move it to the file of its module", file, method, path, module)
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

type openAPIServer struct {
	URL       string `yaml:"url"`
	Variables map[string]struct {
		Default *string `yaml:"default"`
	} `yaml:"variables"`
}

var serverVariable = regexp.MustCompile(`\{[^{}]+\}`)

func (server openAPIServer) pathPrefix() (string, error) {
	var missing []string
	address := serverVariable.ReplaceAllStringFunc(server.URL, func(placeholder string) string {
		name := placeholder[1 : len(placeholder)-1]
		value := server.Variables[name].Default
		if value == nil {
			missing = append(missing, name)
			return placeholder
		}
		return *value
	})
	if len(missing) != 0 {
		return "", fmt.Errorf("server URL %q is missing defaults for %v", server.URL, missing)
	}
	parsed, err := url.Parse(address)
	if err != nil {
		return "", fmt.Errorf("invalid server URL %q: %w", server.URL, err)
	}
	if address == "" || parsed.Opaque != "" || parsed.ForceQuery || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", fmt.Errorf("invalid server base URL %q", server.URL)
	}
	path := parsed.EscapedPath()
	if path != "" && !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return strings.TrimSuffix(path, "/"), nil
}

const additionalOperationsExtension = "x-oai-additionalOperations"

func openAPIOperations(data []byte) (map[string][]string, error) {
	var spec struct {
		Servers []openAPIServer `yaml:"servers"`
		Paths   map[string]struct {
			Servers []openAPIServer      `yaml:"servers"`
			Fields  map[string]yaml.Node `yaml:",inline"`
		} `yaml:"paths"`
	}
	if err := yaml.Unmarshal(data, &spec); err != nil {
		return nil, err
	}
	operations := make(map[string][]string)
	methods := []string{http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut,
		http.MethodPatch, http.MethodDelete, http.MethodOptions, http.MethodTrace}
	for _, path := range slices.Sorted(maps.Keys(spec.Paths)) {
		if !strings.HasPrefix(path, "/") {
			return nil, fmt.Errorf("invalid OpenAPI path %q", path)
		}
		item := spec.Paths[path]
		nodes, err := pathOperationNodes(item.Fields, methods)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		for _, method := range slices.Sorted(maps.Keys(nodes)) {
			if err := recordOpenAPIOperation(operations, path, method, nodes[method], item.Servers, spec.Servers); err != nil {
				return nil, err
			}
		}
	}
	return operations, nil
}

func recordOpenAPIOperation(operations map[string][]string, path, method string, node yaml.Node, pathServers, defaultServers []openAPIServer) error {
	var operation struct {
		Servers []openAPIServer `yaml:"servers"`
		Tags    []string        `yaml:"tags"`
	}
	if err := node.Decode(&operation); err != nil {
		return fmt.Errorf("%s %s: %w", method, path, err)
	}
	servers := operation.Servers
	if len(servers) == 0 {
		servers = pathServers
	}
	if len(servers) == 0 {
		servers = defaultServers
	}
	if len(servers) == 0 {
		servers = []openAPIServer{{URL: "/"}}
	}

	paths := make(map[string]bool)
	for _, server := range servers {
		prefix, err := server.pathPrefix()
		if err != nil {
			return fmt.Errorf("%s %s: %w", method, path, err)
		}
		key := method + " " + prefix + path
		if paths[key] {
			continue
		}
		if _, exists := operations[key]; exists {
			return fmt.Errorf("duplicate effective OpenAPI operation %s", key)
		}
		operations[key] = operation.Tags
		paths[key] = true
	}
	return nil
}

func pathOperationNodes(fields map[string]yaml.Node, methods []string) (map[string]yaml.Node, error) {
	for key := range fields {
		if strings.EqualFold(key, http.MethodConnect) {
			return nil, fmt.Errorf("register CONNECT in %s", additionalOperationsExtension)
		}
	}
	nodes := make(map[string]yaml.Node)
	for _, method := range methods {
		if node, ok := fields[strings.ToLower(method)]; ok {
			nodes[method] = node
		}
	}
	extra, present := fields[additionalOperationsExtension]
	if !present {
		return nodes, nil
	}
	if extra.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("%s must map methods to operations", additionalOperationsExtension)
	}
	var additional map[string]yaml.Node
	if err := extra.Decode(&additional); err != nil {
		return nil, err
	}
	for _, method := range slices.Sorted(maps.Keys(additional)) {
		if method != http.MethodConnect {
			return nil, fmt.Errorf("unsupported additional OpenAPI method %q", method)
		}
		node := additional[method]
		if node.Kind != yaml.MappingNode {
			return nil, fmt.Errorf("%s operation must be an object", method)
		}
		nodes[method] = node
	}
	return nodes, nil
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
			problems = append(problems, fmt.Sprintf("%s: assign a route prefix in modules.json", key))
		}
		tags, documented := operations[key]
		if documented {
			if owner != "" && !slices.Equal(tags, []string{owner}) {
				problems = append(problems, fmt.Sprintf("%s: OpenAPI tags %q must be [%q] for its module", key, tags, owner))
			}
		} else if _, allowed := allowlist[key]; !allowed {
			problems = append(problems, fmt.Sprintf("%s: add an operation to openapi.yaml", key))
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
		"GET /api/sessions-extra: assign a route prefix in modules.json",
		`GET /api/sessions/{id}/artifacts: OpenAPI tags ["conversation"] must be ["artifact"] for its module`,
		"GET /missing: remove stale route_allowlist.json entry",
		"GET /orphan: OpenAPI operation has no Gin route",
		"HEAD /assets/{filepath}: route_allowlist.json entry needs a reason",
		"POST /api/sessions/{id}/artifacts: add an operation to openapi.yaml",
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
