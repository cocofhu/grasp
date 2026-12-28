package handlers_test

import (
	"encoding/json"
	"net/http"
	"reflect"
	"testing"

	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
)

func TestListMCPPresets(t *testing.T) {
	f := newHarness(t)
	w := f.do(http.MethodGet, "/api/mcp-presets", nil)
	var out struct {
		Presets []agentapi.MCPPreset `json:"presets"`
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &out) != nil || len(out.Presets) != 4 {
		t.Fatalf("presets %d %s", w.Code, w.Body.String())
	}
}

func TestListCliBackendModels(t *testing.T) {
	hn := newHarness(t)
	enableAdmin(t, hn.db)
	hn.cookie = hn.login(t)
	w := hn.do(http.MethodGet, "/api/acp-backends/claude_code/models", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	var got struct {
		Models []struct {
			ID          string   `json:"id"`
			Name        string   `json:"name"`
			Vendor      string   `json:"vendor"`
			Tags        []string `json:"tags"`
			Context     int      `json:"context"`
			Recommended bool     `json:"recommended"`
		} `json:"models"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got.Models) == 0 {
		t.Fatal("empty list")
	}
	first := got.Models[0]
	if first.ID == "" || first.Vendor != "anthropic" || first.Context == 0 || len(first.Tags) == 0 {
		t.Fatalf("fields lost: %+v", first)
	}
}

// An unconfigured OpenCode catalog and unknown tools keep the picker usable.
func TestListCliBackendModelsUnlisted(t *testing.T) {
	hn := newHarness(t)
	enableAdmin(t, hn.db)
	hn.cookie = hn.login(t)
	for _, b := range []string{"opencode", "nope"} {
		w := hn.do(http.MethodGet, "/api/acp-backends/"+b+"/models", nil)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: status %d", b, w.Code)
		}
		if body := w.Body.String(); body != `{"models":[]}` {
			t.Fatalf("%s: body = %s", b, body)
		}
	}
}

func TestOpenCodePlatformModelsIncludeZenAndGo(t *testing.T) {
	hn := catalogHarness(t, `{
 "opencode":{"models":{"kimi-k3":{"name":"Kimi K3"},"vendor/model":{"name":"Invalid namespace"},"":{"name":"Blank"}}},
 "anthropic":{"models":{"claude-sonnet-5":{"name":"Claude Sonnet 5"}}},
 "opencode-go":{"models":{"mimo-v2.5":{"name":"MiMo V2.5"},"mimo-v2.5-pro":{"name":"MiMo V2.5 Pro"},"a/b":{"name":"Nested"}," ":{"name":"Blank segment"}}}
}`, http.StatusOK)
	// A site the tool has no own list for must not bypass the models.dev catalog.
	for _, path := range []string{"/api/acp-backends/opencode/models", "/api/acp-backends/opencode/models?site=intl"} {
		w := hn.do(http.MethodGet, path, nil)
		var got struct {
			Models []struct{ ID, Name, Vendor string } `json:"models"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		want := []struct{ ID, Name, Vendor string }{
			{"opencode/kimi-k3", "Kimi K3", "opencode"},
			{"opencode-go/mimo-v2.5", "MiMo V2.5", "opencode-go"},
			{"opencode-go/mimo-v2.5-pro", "MiMo V2.5 Pro", "opencode-go"},
		}
		if w.Code != http.StatusOK || len(got.Models) != len(want) {
			t.Fatalf("%s: official models: %s", path, w.Body.String())
		}
		for i, model := range want {
			if got.Models[i] != model {
				t.Fatalf("%s: model %d = %+v, want %+v", path, i, got.Models[i], model)
			}
		}
	}
}

func TestListCliBackendModelsForSite(t *testing.T) {
	hn := newHarness(t)
	enableAdmin(t, hn.db)
	hn.cookie = hn.login(t)
	ioa, ok := clicatalog.SiteModels("codebuddy", "ioa")
	if !ok || len(ioa) == 0 || ioa[0].ID != "claude-sonnet-5" {
		t.Fatal("missing site models")
	}
	for path, want := range map[string][]clicatalog.Model{
		"/api/acp-backends/codebuddy/models?site=ioa":     ioa,
		"/api/acp-backends/codebuddy/models?site=":        clicatalog.Models("codebuddy"),
		"/api/acp-backends/codebuddy/models?site=staging": clicatalog.Models("codebuddy"),
		"/api/acp-backends/trae/models?site=cn":           clicatalog.Models("trae"),
		"/api/acp-backends/kimi_code/models?site=cn":      clicatalog.Models("kimi_code"),
	} {
		w := hn.do(http.MethodGet, path, nil)
		var got struct {
			Models []clicatalog.Model `json:"models"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if w.Code != http.StatusOK || len(got.Models) == 0 || !reflect.DeepEqual(got.Models, want) {
			t.Fatalf("%s: %s", path, w.Body.String())
		}
	}
}

func TestOpenCodePlatformModelsCatalogFailure(t *testing.T) {
	hn := catalogHarness(t, "", http.StatusBadGateway)
	w := hn.do(http.MethodGet, "/api/acp-backends/opencode/models", nil)
	var got map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if _, ok := got["models"]; ok || w.Code != http.StatusBadGateway || got["code"] != "model_catalog_unavailable" || got["message"] == "" {
		t.Fatalf("unexpected catalog failure: %s", w.Body.String())
	}
}
