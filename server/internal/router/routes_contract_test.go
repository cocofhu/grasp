package router

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/handlers"
	"github.com/cocofhu/grasp/internal/identity"
	auth "github.com/cocofhu/grasp/internal/identity/httpapi"
	"github.com/gin-gonic/gin"
	"gopkg.in/yaml.v3"
)

func TestRoutesContract(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := &handlers.Handlers{Auth: &auth.HTTP{}, APIKeys: identity.NewWorkflowAPIKeys(nil, nil)}
	routes := newPlatform(h, func() *config.Config { return nil }).Routes()

	var manifest struct {
		Modules map[string]struct {
			Routes []string `json:"routes"`
		} `json:"modules"`
	}
	if err := json.Unmarshal(readContractFile(t, "../../modules.json"), &manifest); err != nil {
		t.Fatalf("modules.json: %v", err)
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

	operations, err := openAPIOperations(readContractFile(t, "../../openapi.yaml"))
	if err != nil {
		t.Fatalf("openapi.yaml: %v", err)
	}
	var allowlist map[string]string
	if err := json.Unmarshal(readContractFile(t, "route_allowlist.json"), &allowlist); err != nil {
		t.Fatalf("route_allowlist.json: %v", err)
	}
	if allowlist == nil {
		t.Fatal("route_allowlist.json must be a JSON object")
	}
	for _, problem := range routeContractProblems(routes, prefixes, operations, allowlist) {
		t.Error(problem)
	}
	t.Logf("%d Gin routes, %d route prefixes, %d OpenAPI operations, %d allowlist entries",
		len(routes), len(prefixes), len(operations), len(allowlist))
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
	for shape != "" {
		if owner := prefixes[shape]; owner != "" {
			return owner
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
		for _, method := range methods {
			node, ok := item.Fields[strings.ToLower(method)]
			if !ok {
				continue
			}
			var operation struct {
				Servers []openAPIServer `yaml:"servers"`
				Tags    []string        `yaml:"tags"`
			}
			if err := node.Decode(&operation); err != nil {
				return nil, fmt.Errorf("%s %s: %w", method, path, err)
			}
			servers := operation.Servers
			if len(servers) == 0 {
				servers = item.Servers
			}
			if len(servers) == 0 {
				servers = spec.Servers
			}
			if len(servers) == 0 {
				servers = []openAPIServer{{URL: "/"}}
			}

			paths := make(map[string]bool)
			for _, server := range servers {
				prefix, err := server.pathPrefix()
				if err != nil {
					return nil, fmt.Errorf("%s %s: %w", method, path, err)
				}
				key := method + " " + prefix + path
				if paths[key] {
					continue
				}
				if _, exists := operations[key]; exists {
					return nil, fmt.Errorf("duplicate effective OpenAPI operation %s", key)
				}
				operations[key] = operation.Tags
				paths[key] = true
			}
		}
	}
	return operations, nil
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
  /runs/{id}:
    get: {tags: [run]}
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
		"GET /api/runs/{id}":           {"run"},
		"GET /v1/artifacts/":           {"artifact"},
		"HEAD /download/v1/artifacts/": {"artifact"},
	}
	if !maps.EqualFunc(got, want, slices.Equal) {
		t.Errorf("operations %v, want %v", got, want)
	}

	const duplicate = `
servers: [{url: /api}]
paths:
  /runs:
    get: {tags: [run]}
  /api/runs:
    servers: [{url: /}]
    get: {tags: [run]}
`
	if _, err := openAPIOperations([]byte(duplicate)); err == nil || !strings.Contains(err.Error(), "duplicate effective OpenAPI operation GET /api/runs") {
		t.Errorf("effective path collision: %v", err)
	}
}

func TestRouteContractReportsDrift(t *testing.T) {
	routes := gin.RoutesInfo{
		{Method: http.MethodGet, Path: "/"},
		{Method: http.MethodGet, Path: "/api/runs/:id/artifacts"},
		{Method: http.MethodPost, Path: "/api/runs/:id/artifacts"},
		{Method: http.MethodHead, Path: "/assets/*filepath"},
		{Method: http.MethodGet, Path: "/api/runs-extra"},
	}
	prefixes := map[string]string{
		"/":                     "http",
		"/api/runs":             "run",
		"/api/runs/:/artifacts": "artifact",
		"/assets/*":             "http",
	}
	operations := map[string][]string{
		"GET /":                        {"http"},
		"GET /api/runs/{id}/artifacts": {"run"},
		"GET /orphan":                  {"http"},
	}
	allowlist := map[string]string{
		"GET /":                   "already documented",
		"GET /api/runs-extra":     "no matching owner",
		"GET /missing":            "no route",
		"HEAD /assets/{filepath}": " ",
	}
	want := []string{
		"GET /: remove stale route_allowlist.json entry",
		"GET /api/runs-extra: assign a route prefix in modules.json",
		`GET /api/runs/{id}/artifacts: OpenAPI tags ["run"] must be ["artifact"] for its module`,
		"GET /missing: remove stale route_allowlist.json entry",
		"GET /orphan: OpenAPI operation has no Gin route",
		"HEAD /assets/{filepath}: route_allowlist.json entry needs a reason",
		"POST /api/runs/{id}/artifacts: add an operation to openapi.yaml",
	}
	got := routeContractProblems(routes, prefixes, operations, allowlist)
	if !slices.Equal(got, want) {
		t.Errorf("got:\n%s\n\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
