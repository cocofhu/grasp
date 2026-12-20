package handlers_test

import (
	"strings"
	"testing"

	installationschema "github.com/cocofhu/grasp/internal/installation/schema"
)

func TestInstallationSettings(t *testing.T) {
	h := newHarness(t)
	w := h.do("GET", "/api/installation", nil)
	if w.Code != 200 || jsonField(w.Body.String(), "name") != installationschema.DefaultInstallationName {
		t.Fatal(w.Body.String())
	}
	w = h.do("PUT", "/api/installation", map[string]any{"name": "Installation", "description": "updated", "variables": []map[string]any{{"name": "TOKEN", "type": "string", "value": "ignored"}}})
	if w.Code != 200 || jsonField(w.Body.String(), "description") != "updated" || strings.Contains(w.Body.String(), "variables") {
		t.Fatal(w.Body.String())
	}
	for _, body := range []any{map[string]any{"name": " "}, "invalid"} {
		if w = h.do("PUT", "/api/installation", body); w.Code != 400 {
			t.Fatalf("invalid settings %d", w.Code)
		}
	}
	for _, method := range []string{"POST", "DELETE"} {
		if w = h.do(method, "/api/installation", nil); w.Code != 404 {
			t.Fatalf("singleton mutation %s = %d", method, w.Code)
		}
	}
}

func TestInstallationUnavailableFailsClosed(t *testing.T) {
	h := newHarness(t)
	h.h.Installation = nil
	for _, method := range []string{"GET", "PUT"} {
		if w := h.do(method, "/api/installation", nil); w.Code != 500 {
			t.Fatalf("missing installation %s: %d", method, w.Code)
		}
	}
}

func jsonField(body, key string) string {
	// tiny extractor: "key":"value"
	needle := `"` + key + `":"`
	i := strings.Index(body, needle)
	if i < 0 {
		return ""
	}
	rest := body[i+len(needle):]
	j := strings.IndexByte(rest, '"')
	if j < 0 {
		return ""
	}
	return rest[:j]
}
