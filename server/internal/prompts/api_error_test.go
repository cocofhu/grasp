package prompts

import (
	"encoding/json"
	"errors"
	"fmt"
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
func TestErrorsCatalogMatchesWebCopy(t *testing.T) {
	placeholder := regexp.MustCompile(`\{\{\.(\w)(\w*)\}\}`)
	for _, l := range lang.Supported {
		raw, err := os.ReadFile(filepath.Join("..", "..", "..", "web", "src", "locales", string(l), "errors.json"))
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
			code, ok := strings.CutPrefix(string(key), "errors.")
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
	cause := NewError(ErrorsSandboxNotRunning, Args{"Status": "stopped"})
	err := APIError(http.StatusServiceUnavailable, ErrorsSandboxRecoveryFailed, Args{"Detail": cause})
	if err.Code != apperr.SandboxRecoveryFailed || err.Status != http.StatusServiceUnavailable || err.Msg != Text(lang.EN, ErrorsSandboxRecoveryFailed, Args{"Detail": cause}) {
		t.Fatalf("APIError = %+v", err)
	}
	for _, l := range lang.Supported {
		r := err.Response(l)
		if r.Message != Text(l, ErrorsSandboxRecoveryFailed, Args{"Detail": cause}) || r.Params["detail"] != Text(l, ErrorsSandboxNotRunning, Args{"Status": "stopped"}) {
			t.Fatalf("%s response = %+v", l, r)
		}
	}
	coded := APIError(http.StatusConflict, ErrorsSandboxRecoveryFailed, Args{"Detail": errors.Join(APIError(http.StatusConflict, ErrorsSandboxNotRunning, Args{"Status": "stopped"}))})
	if nested, ok := coded.Response(lang.EN).Params["detail"].(apperr.Response); !ok || nested.Code != apperr.SandboxNotRunning || nested.Params["status"] != "stopped" {
		t.Fatalf("a coded error arg must keep its code: %#v", coded.Response(lang.EN).Params["detail"])
	}
	if got := Message(lang.ZH, err); got != Text(lang.ZH, ErrorsSandboxRecoveryFailed, Args{"Detail": cause}) {
		t.Fatalf("Message(zh) = %q", got)
	}
	if !errors.Is(err, cause) {
		t.Fatal("APIError does not wrap its error args")
	}
	for _, inner := range []error{cause, APIError(http.StatusConflict, ErrorsSandboxNotRunning, Args{"Status": "stopped"})} {
		wrapped := APIError(http.StatusServiceUnavailable, ErrorsSandboxRecoveryFailed, Args{"Detail": fmt.Errorf("resume: %w", inner)})
		for _, l := range lang.Supported {
			r := wrapped.Response(l)
			want := "resume: " + Message(l, inner)
			if r.Params["detail"] != want || !strings.Contains(r.Message, want) {
				t.Fatalf("%s: wrapped detail = %+v, want %q", l, r, want)
			}
		}
	}
}
