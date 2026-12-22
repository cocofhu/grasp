package handlers_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	credential "github.com/cocofhu/grasp/plugins/agent/credentials"
	"github.com/cocofhu/grasp/plugins/agent/lifecycle/lifecycletest"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig"
)

func TestDeviceLoginHTTPContract(t *testing.T) {
	setSecretsKey(t)
	hn := newHarness(t)
	hn.h.Credentials = lifecycletest.NewCredentialService(hn.db, modelconfig.DeleteConnectionsForCredential)
	wire := newM4HTTPContract(t, hn)
	const base = "/api/installation/credentials/"
	for _, provider := range []string{"github", "codex"} {
		path := base + provider + "/device"
		wire.request(provider+"_disabled", http.MethodGet, path, nil, http.StatusOK)
		wire.request(provider+"_disabled_start", http.MethodPost, path, nil, http.StatusNotFound)
	}

	var authorized atomic.Bool
	github := newDeviceGitHub(t, &authorized)
	openAI := newDeviceOpenAI(t, &authorized, false)
	now := func() time.Time { return time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC) }
	githubFlow := credential.NewGitHubDeviceFlow(hn.credentials(), func() string { return "client-id" })
	githubFlow.SetBaseURLs(github.URL, github.URL)
	githubFlow.SetClock(now)
	codexFlow := credential.NewCodexDeviceFlow(hn.credentials(), openAI.URL)
	codexFlow.SetClock(now)
	hn.h.GitHubDevice = githubFlow
	hn.h.CodexDevice = codexFlow

	for _, provider := range []string{"github", "codex"} {
		path := base + provider + "/device"
		wire.request(provider+"_enabled", http.MethodGet, path, nil, http.StatusOK)
		wire.record(provider+"_anonymous", hn.doWithCookie(http.MethodGet, path, nil, ""), http.StatusUnauthorized)

		foreign := httptest.NewRequest(http.MethodPost, path, nil)
		foreign.Header.Set("Origin", "https://other.example.com")
		foreign.AddCookie(&http.Cookie{Name: "cf_session", Value: hn.cookie})
		denied := httptest.NewRecorder()
		hn.r.ServeHTTP(denied, foreign)
		wire.record(provider+"_cross_origin", denied, http.StatusForbidden)
		wire.request(provider+"_invalid_body", http.MethodPost, path, []string{"invalid"}, http.StatusBadRequest)

		start := wire.request(provider+"_start", http.MethodPost, path, map[string]string{"name": provider}, http.StatusOK).(map[string]any)
		sessionID, ok := start["sessionId"].(string)
		if !ok || sessionID == "" {
			t.Fatalf("%s start response has no session ID: %v", provider, start)
		}
		start["sessionId"] = "<session-id>"
		if provider == "codex" {
			if uri, ok := start["verificationUri"].(string); ok && strings.HasPrefix(uri, openAI.URL) {
				start["verificationUri"] = "<upstream>" + strings.TrimPrefix(uri, openAI.URL)
			}
		}
		poll := path + "/" + sessionID + "/poll"
		wire.request(provider+"_pending", http.MethodPost, poll, nil, http.StatusOK)
		wire.request(provider+"_cancel", http.MethodDelete, path+"/"+sessionID, nil, http.StatusOK)
		wire.request(provider+"_missing_session", http.MethodPost, poll, nil, http.StatusNotFound)
	}
	wire.assertGolden("device_login_http_contract.json")
}
