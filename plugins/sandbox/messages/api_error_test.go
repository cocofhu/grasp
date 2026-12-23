package messages

import (
	"errors"
	"fmt"
	"net/http"
	"testing"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/kernel/i18n"
)

func TestAPIError(t *testing.T) {
	cause := i18n.NewError(ErrorsSandboxNotRunning, i18n.Args{"Status": "stopped"})
	err := apperr.APIError(http.StatusServiceUnavailable, ErrorsSandboxRecoveryFailed, i18n.Args{"Detail": cause})
	if err.Code != "sandbox_recovery_failed" || err.Status != http.StatusServiceUnavailable || err.Msg != i18n.Text(i18n.EN, ErrorsSandboxRecoveryFailed, i18n.Args{"Detail": cause}) {
		t.Fatalf("APIError = %+v", err)
	}
	coded := apperr.APIError(http.StatusServiceUnavailable, ErrorsSandboxBridgeNotReady, i18n.Args{"Detail": errors.Join(err)})
	for _, l := range i18n.Supported {
		r := err.Response(l)
		if r.Message != err.Msg || r.Params["detail"] != i18n.Text(l, ErrorsSandboxNotRunning, i18n.Args{"Status": "stopped"}) {
			t.Fatalf("%s response = %+v", l, r)
		}
		nested, ok := coded.Response(l).Params["detail"].(apperr.Response)
		if !ok || nested.Code != err.Code || nested.Message != err.Msg || nested.Params["detail"] != r.Params["detail"] {
			t.Fatalf("%s nested response = %+v", l, nested)
		}
	}
	if got := i18n.Message(i18n.ZH, err); got != i18n.Text(i18n.ZH, ErrorsSandboxRecoveryFailed, i18n.Args{"Detail": cause}) {
		t.Fatalf("i18n.Message(zh) = %q", got)
	}
	if !errors.Is(err, cause) {
		t.Fatal("APIError does not wrap its error args")
	}
	for _, inner := range []error{cause, apperr.APIError(http.StatusConflict, ErrorsSandboxNotRunning, i18n.Args{"Status": "stopped"})} {
		wrapped := apperr.APIError(http.StatusServiceUnavailable, ErrorsSandboxRecoveryFailed, i18n.Args{"Detail": fmt.Errorf("resume: %w", inner)})
		wantMessage := i18n.Text(i18n.EN, ErrorsSandboxRecoveryFailed, i18n.Args{"Detail": "resume: " + i18n.Message(i18n.EN, inner)})
		for _, l := range i18n.Supported {
			r := wrapped.Response(l)
			wantDetail := "resume: " + i18n.Message(l, inner)
			if r.Params["detail"] != wantDetail || r.Message != wantMessage {
				t.Fatalf("%s: wrapped response = %+v, want message %q and detail %q", l, r, wantMessage, wantDetail)
			}
		}
	}
}
