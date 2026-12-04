package handlers_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/cocofhu/grasp/internal/clicatalog"
)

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
	for path, first := range map[string]string{
		"/api/acp-backends/codebuddy/models?site=ioa":     "claude-sonnet-5",
		"/api/acp-backends/codebuddy/models?site=staging": "deepseek-v4.1-flash",
		"/api/acp-backends/kimi_code/models?site=cn":      clicatalog.Models("kimi_code")[0].ID,
	} {
		w := hn.do(http.MethodGet, path, nil)
		var got struct {
			Models []struct{ ID string } `json:"models"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if w.Code != http.StatusOK || len(got.Models) == 0 || got.Models[0].ID != first {
			t.Fatalf("%s: %s", path, w.Body.String())
		}
	}
}

func TestOpenCodePlatformModelsCatalogFailure(t *testing.T) {
	hn := catalogHarness(t, "", http.StatusBadGateway)
	w := hn.do(http.MethodGet, "/api/acp-backends/opencode/models", nil)
	var got struct {
		Models []any  `json:"models"`
		Error  string `json:"error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if w.Code != http.StatusOK || got.Models == nil || len(got.Models) != 0 || got.Error == "" {
		t.Fatalf("catalog failure removed model default fallback: %s", w.Body.String())
	}
}
