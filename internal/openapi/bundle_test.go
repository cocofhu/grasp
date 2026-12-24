package openapi

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/buildmanifest"
)

func sourceFile(t *testing.T, root, owner, name, content string) {
	t.Helper()
	file := filepath.Join(root, "plugins", owner, "openapi", name)
	if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

const document = `openapi: 3.0.3
info: {title: Demo, version: "1"}
servers: [{url: /api}]
tags: [{name: tree}, {name: unused}]
`

const pathFile = `/tree/{id}:
  get:
    operationId: tree
    tags: [tree]
    security: [{Session: []}]
    responses:
      '200': {$ref: '#/components/responses/Tree'}
`

func fixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	sourceFile(t, root, "http", "document.yaml", document)
	sourceFile(t, root, "http", "components/securitySchemes.yaml", `Session: {type: apiKey, in: cookie, name: sid}
Unused: {type: http, scheme: bearer}`)
	sourceFile(t, root, "tree", "paths/tree.yaml", pathFile)
	sourceFile(t, root, "tree", "components/responses.yaml", `Tree:
  description: A tree
  content:
    application/json:
      schema: {$ref: '#/components/schemas/Node'}`)
	sourceFile(t, root, "tree", "components/schemas.yaml", `Node:
  type: object
  properties:
    children: {type: array, items: {$ref: '#/components/schemas/Node'}}
    value: {$ref: '#/components/schemas/Leaf'}
Leaf: {type: string}
Detached: {oneOf: [{$ref: '#/components/schemas/Unreachable'}]}
Unreachable: {$ref: '#/components/schemas/Detached'}`)
	return root
}

func TestProjectKeepsTransitiveReferencesAndSecurity(t *testing.T) {
	root := fixture(t)
	sourceFile(t, root, "unselected", "paths/invalid.yaml", "broken: [")
	bundle, err := Read(root, []buildmanifest.Plugin{{Name: "http"}, {Name: "tree", Mount: true, Routes: []string{"GET /api/tree/:id"}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := bundle.Project(); err != nil {
		t.Fatal(err)
	}
	if got := bundle.Operations["GET /api/tree/{id}"]; !slices.Equal(got, []string{"tree"}) {
		t.Fatalf("routes %v", bundle.Operations)
	}
	if got := bundle.Document["tags"].([]any); len(got) != 1 || got[0].(object)["name"] != "tree" {
		t.Fatalf("tags %v", got)
	}
	checkComponents(t, bundle, "schemas", "Leaf", "Node")
	checkComponents(t, bundle, "securitySchemes", "Session")
	checkComponents(t, bundle, "responses", "Tree")
	if err := bundle.SelectSchemas([]string{"Leaf"}); err != nil {
		t.Fatal(err)
	}
	checkComponents(t, bundle, "schemas", "Leaf")
	if len(bundle.Document["paths"].(object)) != 0 || len(bundle.Document["components"].(object)) != 1 {
		t.Fatal("schema projection retained routes or unrelated components")
	}
}

func checkComponents(t *testing.T, bundle *Bundle, group string, want ...string) {
	t.Helper()
	entries := bundle.Document["components"].(object)[group].(object)
	if got := slices.Sorted(maps.Keys(entries)); !slices.Equal(got, want) {
		t.Fatalf("%s %v want %v", group, got, want)
	}
}

func TestRejectsConflictingSources(t *testing.T) {
	tests := []struct{ name, filename, input, want string }{
		{"duplicate document", "document.yaml", document, "duplicate OpenAPI document"},
		{"duplicate path", "paths/tree.yaml", pathFile, "duplicate OpenAPI path"},
		{"same shape", "paths/tree.yaml", `/tree/{other}: {get: {operationId: other, tags: [tree]}}`, "duplicate effective OpenAPI operation"},
		{"same effective route", "paths/tree.yaml", `/api/tree/{id}: {servers: [{url: /}], get: {operationId: other, tags: [tree]}}`, "duplicate effective OpenAPI operation"},
		{"duplicate ID", "paths/tree.yaml", `/other: {get: {operationId: tree, tags: [tree]}}`, "duplicate operationId"},
		{"duplicate additional ID", "paths/tree.yaml", `/other: {x-oai-additionalOperations: {CONNECT: {operationId: tree, tags: [tree]}}}`, "duplicate operationId"},
		{"wrong module", "paths/tree.yaml", `/other: {post: {operationId: other, tags: [author]}}`, "expected module tag"},
		{"missing ID", "paths/tree.yaml", `/other: {get: {tags: [tree]}}`, "missing operationId"},
		{"duplicate component", "components/schemas.yaml", `Node: {type: number}`, "duplicate OpenAPI component"},
		{"duplicate YAML key", "components/schemas.yaml", "A: {}\nA: {}", "already defined"},
		{"multiple documents", "components/schemas.yaml", "A: {}\n---\nB: {}", "one nonempty YAML object"},
		{"bad group", "components/typo.yaml", "A: {}", "invalid component group"},
		{"malformed path", "paths/tree.yaml", "invalid: {}", "invalid OpenAPI path"},
		{"invalid server", "paths/tree.yaml", `/other: {servers: [{url: '/{base}'}], get: {operationId: other, tags: [tree]}}`, "missing defaults"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			root := fixture(t)
			sourceFile(t, root, "extra", tc.filename, tc.input)
			_, err := Read(root, []buildmanifest.Plugin{{Name: "http"}, {Name: "tree"}, {Name: "extra"}})
			if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "openapi/") {
				t.Fatalf("got %v want %s with source", err, tc.want)
			}
		})
	}
}

func TestRejectsUnresolvedReferences(t *testing.T) {
	for _, tc := range []struct{ name, filename, input, want string }{
		{"missing schema", "components/responses.yaml", `Tree: {$ref: '#/components/schemas/Missing'}`, "#/components/schemas/Missing"},
		{"unreachable schema", "components/responses.yaml", `Tree: {}
Unreachable: {$ref: '#/components/schemas/Missing'}`, "#/components/schemas/Missing"},
		{"remote schema", "components/responses.yaml", `Tree: {$ref: 'https://example.org/x'}`, "unsupported OpenAPI reference"},
		{"unknown scheme", "paths/tree.yaml", strings.Replace(pathFile, "Session", "Unknown", 1), "#/components/securitySchemes/Unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := fixture(t)
			sourceFile(t, root, "tree", tc.filename, tc.input)
			b, err := Read(root, []buildmanifest.Plugin{{Name: "http"}, {Name: "tree"}})
			if err != nil {
				t.Fatal(err)
			}
			if err := b.Project(); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v want %s", err, tc.want)
			}
		})
	}
}

func TestMountChecksPluginOwnership(t *testing.T) {
	root := fixture(t)
	_, err := Read(root, []buildmanifest.Plugin{{Name: "http"}, {Name: "tree", Mount: true, Routes: []string{"POST /api/tree/:id"}}})
	if err == nil || !strings.Contains(err.Error(), "GET /api/tree/{id} is not declared") {
		t.Fatalf("unexpected error %v", err)
	}
}

func TestRepositoryContract(t *testing.T) {
	const root = "../.."
	for _, path := range []string{"openapi.yaml", "openapi"} {
		if _, err := os.Stat(filepath.Join(root, "server", path)); !os.IsNotExist(err) {
			t.Fatalf("obsolete contract source %s remains, move new definitions to the providing plugin", path)
		}
	}
	bundle, err := Repository(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := bundle.Operations["GET /preview-pick.js"]; !ok {
		t.Fatal("full contract is missing the preview script")
	}
	if err := bundle.SelectSchemas([]string{"ConversationSubmitReference", "ReferenceSearchResult"}); err != nil {
		t.Fatal(err)
	}
	schemas := bundle.Document["components"].(object)["schemas"].(object)
	if schemas["ExtensionReferenceCandidate"] == nil || schemas["ArtifactMetadata"] != nil {
		t.Fatal("unprojected reference data includes unrelated schemas or lost extension types")
	}
}

func TestAdditionalOperationKeepsItsOwnServerAndComponents(t *testing.T) {
	root := fixture(t)
	sourceFile(t, root, "tree", "paths/tree.yaml", `/tunnel/{target}:
  servers: [{url: /fallback}]
  x-oai-additionalOperations:
    CONNECT:
      operationId: connectTree
      servers: [{url: 'https://example.test/{base}/', variables: {base: {default: tunnel}}}]
      tags: [tree]
      responses:
        '200': {$ref: '#/components/responses/Tree'}`)
	bundle, err := Read(root, []buildmanifest.Plugin{{Name: "http"}, {Name: "tree"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := bundle.Project(); err != nil {
		t.Fatal(err)
	}
	if _, ok := bundle.Operations["CONNECT /tunnel/tunnel/{target}"]; !ok {
		t.Fatalf("operations %v", bundle.Operations)
	}
	checkComponents(t, bundle, "schemas", "Leaf", "Node")
}
