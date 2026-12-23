package prompts

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/lang"
)

// The browser shows the web copy of a code and a stored record the catalog
// copy, so both must read the same.
func checkWebCopy(t *testing.T, localeFS fs.FS) {
	placeholder := regexp.MustCompile(`\{\{\.(\w)(\w*)\}\}`)
	for _, l := range lang.Supported {
		raw, err := os.ReadFile(filepath.Join("..", "..", "web", "src", "locales", string(l), "errors.json"))
		if err != nil {
			t.Fatal(err)
		}
		var web struct{ Errors map[string]string }
		if err := json.Unmarshal(raw, &web); err != nil {
			t.Fatal(err)
		}
		catalog, err := entries(localeFS, l)
		if err != nil {
			t.Fatal(err)
		}
		for key, src := range catalog {
			code, ok := strings.CutPrefix(key, "errors.")
			if !ok {
				continue
			}
			if !slices.Contains(apperr.Codes(), code) {
				t.Errorf("%s: %s is not a registered code", l, key)
			}
			want := placeholder.ReplaceAllStringFunc(src, func(m string) string {
				p := placeholder.FindStringSubmatch(m)
				return "{" + strings.ToLower(p[1]) + p[2] + "}"
			})
			if got := web.Errors[code]; got != want {
				t.Errorf("%s: web copy of %s is %q, catalog renders %q", l, code, got, want)
			}
		}
	}
}

func TestAPIError(t *testing.T) {
	src := MustLoad(os.DirFS("../../plugins/sandbox/messages"))
	ErrorsSandboxNotRunning := src.Key("errors.sandbox_not_running")
	ErrorsSandboxRecoveryFailed := src.Key("errors.sandbox_recovery_failed")
	ErrorsSandboxBridgeNotReady := src.Key("errors.sandbox_bridge_not_ready")

	cause := NewError(ErrorsSandboxNotRunning, Args{"Status": "stopped"})
	err := APIError(http.StatusServiceUnavailable, ErrorsSandboxRecoveryFailed, Args{"Detail": cause})
	if err.Code != apperr.SandboxRecoveryFailed || err.Status != http.StatusServiceUnavailable || err.Msg != Text(lang.EN, ErrorsSandboxRecoveryFailed, Args{"Detail": cause}) {
		t.Fatalf("APIError = %+v", err)
	}
	coded := APIError(http.StatusServiceUnavailable, ErrorsSandboxBridgeNotReady, Args{"Detail": errors.Join(err)})
	for _, l := range lang.Supported {
		r := err.Response(l)
		if r.Message != err.Msg || r.Params["detail"] != Text(l, ErrorsSandboxNotRunning, Args{"Status": "stopped"}) {
			t.Fatalf("%s response = %+v", l, r)
		}
		nested, ok := coded.Response(l).Params["detail"].(apperr.Response)
		if !ok || nested.Code != err.Code || nested.Message != err.Msg || nested.Params["detail"] != r.Params["detail"] {
			t.Fatalf("%s nested response = %+v", l, nested)
		}
	}
	if got := Message(lang.ZH, err); got != Text(lang.ZH, ErrorsSandboxRecoveryFailed, Args{"Detail": cause}) {
		t.Fatalf("Message(zh) = %q", got)
	}
	if !errors.Is(err, cause) {
		t.Fatal("APIError does not wrap its error args")
	}
	for _, inner := range []error{cause, APIError(http.StatusConflict, ErrorsSandboxNotRunning, Args{"Status": "stopped"})} {
		wrapped := APIError(http.StatusServiceUnavailable, ErrorsSandboxRecoveryFailed, Args{"Detail": fmt.Errorf("resume: %w", inner)})
		wantMessage := Text(lang.EN, ErrorsSandboxRecoveryFailed, Args{"Detail": "resume: " + Message(lang.EN, inner)})
		for _, l := range lang.Supported {
			r := wrapped.Response(l)
			wantDetail := "resume: " + Message(l, inner)
			if r.Params["detail"] != wantDetail || r.Message != wantMessage {
				t.Fatalf("%s: wrapped response = %+v, want message %q and detail %q", l, r, wantMessage, wantDetail)
			}
		}
	}
}
