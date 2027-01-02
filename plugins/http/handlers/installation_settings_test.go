package handlers_test

import (
	"net/http"
	"strings"
	"testing"

	identitycodes "github.com/cocofhu/grasp/plugins/identity/api/errcodes"
	installationschema "github.com/cocofhu/grasp/plugins/identity/installation/schema"
)

func TestInstallationSettings(t *testing.T) {
	h := newHarness(t)
	w := h.do("GET", "/api/installation", nil)
	if w.Code != 200 || parseJSON(t, w)["name"] != installationschema.DefaultInstallationName {
		t.Fatal(w.Body.String())
	}
	w = h.do("PUT", "/api/installation", map[string]any{"name": "Installation", "description": "updated", "variables": []map[string]any{{"name": "TOKEN", "type": "string", "value": "ignored"}}})
	if w.Code != 200 || parseJSON(t, w)["description"] != "updated" || strings.Contains(w.Body.String(), "variables") {
		t.Fatal(w.Body.String())
	}
	if w = h.do("PUT", "/api/installation", "invalid"); w.Code != http.StatusBadRequest {
		t.Fatalf("invalid settings %d", w.Code)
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

func TestInstallationProfilePatch(t *testing.T) {
	h := newHarness(t)
	const path = "/api/installation"
	w := h.do(http.MethodPatch, path, map[string]string{"name": "  Studio  ", "unknownModelDisplayName": " model "})
	if w.Code != http.StatusOK || parseJSON(t, w)["name"] != "Studio" || parseJSON(t, w)["unknownModelDisplayName"] != "model" {
		t.Fatalf("valid patch: %d %s", w.Code, w.Body)
	}
	for _, tc := range []struct {
		body map[string]string
		code string
	}{
		{map[string]string{"name": " "}, string(identitycodes.InstallationNameRequired)},
		{map[string]string{"name": "replacement", "unknownModelDisplayName": strings.Repeat("x", 65)}, string(identitycodes.ModelDisplayNameTooLong)},
	} {
		w = h.do(http.MethodPatch, path, tc.body)
		if w.Code != http.StatusBadRequest || parseJSON(t, w)["code"] != tc.code {
			t.Fatalf("invalid patch: %d %s", w.Code, w.Body)
		}
	}
	w = h.do(http.MethodGet, path, nil)
	if w.Code != http.StatusOK || parseJSON(t, w)["name"] != "Studio" || parseJSON(t, w)["unknownModelDisplayName"] != "model" {
		t.Fatalf("failed patch changed the profile: %d %s", w.Code, w.Body)
	}
	if err := h.db.Delete(&installationschema.Setting{}, map[string]any{"key": installationschema.KeySystemName}).Error; err != nil {
		t.Fatal(err)
	}
	w = h.do(http.MethodPatch, path, map[string]string{"name": "new"})
	if w.Code != http.StatusNotFound {
		t.Fatalf("missing profile: %d %s", w.Code, w.Body)
	}
}
