package handlers_test

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestWorkflowLanguageIsVersioned(t *testing.T) {
	h := newHarness(t)
	body := map[string]any{
		"name": "Workflow language", "language": "en",
		"nodes": []map[string]any{
			{"id": "in", "type": "input", "label": "Start", "language": "zh-CN"},
			{"id": "out", "type": "output", "label": "End"},
		},
		"edges": []map[string]any{{"id": "e", "source": "in", "target": "out"}},
	}
	created := h.do("POST", "/api/workflows", body)
	if created.Code != 200 {
		t.Fatalf("create: %d %s", created.Code, created.Body)
	}
	var draft struct {
		ID       string                       `json:"id"`
		Language string                       `json:"language"`
		Nodes    []struct{ Language *string } `json:"nodes"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &draft); err != nil {
		t.Fatal(err)
	}
	if draft.Language != "en" || len(draft.Nodes) != 2 || draft.Nodes[0].Language != nil {
		t.Fatalf("workflow persisted node language: %s", created.Body)
	}
	if saved, ok := h.h.WF.Get(draft.ID); !ok || saved.Graph.Nodes[0].Language != "" {
		t.Fatalf("stored workflow contains a node language: %+v", saved.Graph.Nodes)
	}
	path := "/api/workflows/" + draft.ID
	if w := h.do("POST", path+"/publish", nil); w.Code != 200 {
		t.Fatalf("publish: %d %s", w.Code, w.Body)
	}
	body["language"] = "zh-CN"
	if w := h.do("PUT", path, body); w.Code != 200 || !strings.Contains(w.Body.String(), `"version":2`) {
		t.Fatalf("save language as a new version: %d %s", w.Code, w.Body)
	}
	body["language"] = "en-US"
	if w := h.do("PUT", path, body); w.Code != 400 {
		t.Fatalf("invalid language: %d %s", w.Code, w.Body)
	}
	if w := h.do("GET", path+"/versions/1/graph", nil); w.Code != 200 || !strings.Contains(w.Body.String(), `"language":"en"`) {
		t.Fatalf("version graph language: %d %s", w.Code, w.Body)
	}
	var got struct {
		Language          string                    `json:"language"`
		PublishedSnapshot struct{ Language string } `json:"publishedSnapshot"`
	}
	w := h.do("GET", path, nil)
	if err := json.Unmarshal(w.Body.Bytes(), &got); w.Code != 200 || err != nil || got.Language != "zh-CN" || got.PublishedSnapshot.Language != "en" {
		t.Fatalf("draft and published languages: %d %s (%v)", w.Code, w.Body, err)
	}
}

// TestSaveWorkflowStatusGuard covers f6/f7: after publish, PUT with no graph
// diff keeps published (even when client always sends draft intent); graph
// change downgrades; metadata-only updates land without downgrade. Also
// exercises LiftInputVariables so variables in input.config do not look like
// a spurious graph diff vs DB Graph.Variables.
func TestSaveWorkflowStatusGuard(t *testing.T) {
	h := newHarness(t)

	body := map[string]any{
		"name": "Guard", "description": "",
		"nodes": []map[string]any{
			{
				"id": "in", "type": "input", "label": "Start",
				"position": map[string]any{"x": 0, "y": 0},
				"config": map[string]any{
					"variables": []map[string]any{
						{"name": "repo", "type": "string", "value": "a"},
					},
				},
			},
			{"id": "out", "type": "output", "label": "End", "position": map[string]any{"x": 1, "y": 0}, "config": map[string]any{}},
		},
		"edges": []map[string]any{{"id": "e", "source": "in", "target": "out"}},
	}
	w := h.do("POST", "/api/workflows", body)
	if w.Code != 200 {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	var created map[string]any
	json.Unmarshal(w.Body.Bytes(), &created)
	id, _ := created["id"].(string)

	if id == "" {
		t.Fatal("no id")
	}
	if created["status"] != "draft" {
		t.Fatalf("create status=%v", created["status"])
	}

	if w := h.do("POST", "/api/workflows/"+id+"/publish", nil); w.Code != 200 {
		t.Fatalf("publish: %d %s", w.Code, w.Body)
	}

	// Identical PUT (variables still in input.config as DTO shape) is a
	// version no-op and stays published.
	body["id"] = id
	w = h.do("PUT", "/api/workflows/"+id, body)
	if w.Code != 200 {
		t.Fatalf("noop put: %d %s", w.Code, w.Body)
	}
	var afterNoop map[string]any
	json.Unmarshal(w.Body.Bytes(), &afterNoop)
	if afterNoop["status"] != "published" || afterNoop["version"] != float64(1) || afterNoop["publishedVersion"] != float64(1) {
		t.Fatalf("noop PUT: status=%v version=%v published=%v", afterNoop["status"], afterNoop["version"], afterNoop["publishedVersion"])
	}

	// Graph change → v2 draft; v1 stays the published version.
	nodes := body["nodes"].([]map[string]any)
	nodes[0]["label"] = "Start Edited"
	w = h.do("PUT", "/api/workflows/"+id, body)
	if w.Code != 200 {
		t.Fatalf("graph put: %d %s", w.Code, w.Body)
	}
	var afterGraph map[string]any
	json.Unmarshal(w.Body.Bytes(), &afterGraph)
	if afterGraph["status"] != "draft" || afterGraph["version"] != float64(2) || afterGraph["publishedVersion"] != float64(1) {
		t.Fatalf("graph change: status=%v version=%v published=%v", afterGraph["status"], afterGraph["version"], afterGraph["publishedVersion"])
	}

	// Versions list carries metadata only.
	w = h.do("GET", "/api/workflows/"+id+"/versions", nil)
	if w.Code != 200 {
		t.Fatalf("versions: %d %s", w.Code, w.Body)
	}
	var versions []map[string]any
	json.Unmarshal(w.Body.Bytes(), &versions)
	if len(versions) != 2 || versions[0]["version"] != float64(2) || versions[0]["source"] != "save" || versions[0]["nodeCount"] != float64(2) {
		t.Fatalf("versions list: %+v", versions)
	}
	if _, ok := versions[0]["publishedAt"]; ok {
		t.Fatalf("v2 must not be published: %+v", versions[0])
	}
	if versions[1]["publishedAt"] == nil {
		t.Fatalf("v1 should carry publishedAt: %+v", versions[1])
	}
	if _, ok := versions[0]["nodes"]; ok {
		t.Fatal("versions list must not include graphs")
	}

	// Any version's graph is readable.
	if w := h.do("GET", "/api/workflows/"+id+"/versions/2/graph", nil); w.Code != 200 {
		t.Fatalf("unpublished version graph: %d %s", w.Code, w.Body)
	}

	// Restore v1 → v3 (restore source); the 404 path for a missing version.
	w = h.do("POST", "/api/workflows/"+id+"/versions/1/restore", nil)
	if w.Code != 200 {
		t.Fatalf("restore: %d %s", w.Code, w.Body)
	}
	var restored map[string]any
	json.Unmarshal(w.Body.Bytes(), &restored)
	if restored["version"] != float64(3) || restored["status"] != "draft" {
		t.Fatalf("restore: %+v", restored)
	}
	if w := h.do("POST", "/api/workflows/"+id+"/versions/42/restore", nil); w.Code != 404 {
		t.Fatalf("restore missing version: %d", w.Code)
	}
}
