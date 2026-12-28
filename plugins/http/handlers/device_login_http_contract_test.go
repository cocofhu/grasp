package handlers_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	credential "github.com/cocofhu/grasp/plugins/agent/credentials"
	device "github.com/cocofhu/grasp/plugins/agent/credentials/api/device"
	"github.com/alicebob/miniredis/v2"

	"github.com/cocofhu/grasp/plugins/agent/lifecycle/lifecycletest"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig"
	"github.com/cocofhu/grasp/plugins/http/router"
)

type deviceProvider struct {
	starts     atomic.Int32
	authorized atomic.Bool
	disabled   bool
	pollError  string
}

func (hn *harness) useDeviceFlows(t *testing.T, github device.GitHubDeviceFlow, codex device.CodexDeviceFlow) {
	closeRedis, err := hn.credentials().ConnectDeviceRedis(t.Context(), "redis://"+miniredis.RunT(t).Addr())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = closeRedis(context.Background()) })
	var routes router.RouteInputs
	routes.Agent.GitHubDevice = github
	routes.Agent.CodexDevice = codex
	hn.r = routes.Router(hn.h, nil)
}

func (hn *harness) mountDeviceProviders(t *testing.T, github, codex *deviceProvider, clock func() time.Time) string {
	t.Helper()
	gh := newDeviceGitHub(t, github)
	openAI := newDeviceOpenAI(t, codex)
	githubFlow := credential.NewGitHubDeviceFlow(hn.credentials(), func() string { return "client-id" })
	githubFlow.SetBaseURLs(gh.URL, gh.URL)
	githubFlow.SetClock(clock)
	codexFlow := credential.NewCodexDeviceFlow(hn.credentials(), openAI.URL)
	codexFlow.SetClock(clock)
	hn.useDeviceFlows(t, githubFlow, codexFlow)
	return openAI.URL
}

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

	var upstream deviceProvider
	now := func() time.Time { return time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC) }
	codexURL := hn.mountDeviceProviders(t, &upstream, &upstream, now)

	for _, provider := range []string{"github", "codex"} {
		path := base + provider + "/device"
		wire.request(provider+"_enabled", http.MethodGet, path, nil, http.StatusOK)
		wire.record(provider+"_anonymous", hn.doWithCookie(http.MethodGet, path, nil, ""), http.StatusUnauthorized)

		before := upstream.starts.Load()
		anonymous := hn.doWithCookie(http.MethodPost, path, map[string]string{"name": provider}, "")
		if anonymous.Code != http.StatusUnauthorized || !strings.Contains(anonymous.Body.String(), `"code":"authentication_required"`) || upstream.starts.Load() != before {
			t.Fatalf("%s anonymous start: %d %s, upstream calls: %d", provider, anonymous.Code, anonymous.Body, upstream.starts.Load()-before)
		}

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
			if uri, ok := start["verificationUri"].(string); ok && strings.HasPrefix(uri, codexURL) {
				start["verificationUri"] = "<upstream>" + strings.TrimPrefix(uri, codexURL)
			}
		}
		poll := path + "/" + sessionID + "/poll"
		wire.request(provider+"_pending", http.MethodPost, poll, nil, http.StatusOK)
		wire.request(provider+"_cancel", http.MethodDelete, path+"/"+sessionID, nil, http.StatusOK)
		wire.request(provider+"_missing_session", http.MethodPost, poll, nil, http.StatusNotFound)
	}
	wire.assertGolden("device_login_http_contract.json")
}

func TestDeviceLoginTerminalStates(t *testing.T) {
	for _, tc := range []struct{ status, githubError, codexError string }{
		{"expired", "expired_token", "deviceauth_expired"},
		{"denied", "access_denied", "authorization_declined"},
	} {
		t.Run(tc.status, func(t *testing.T) {
			setSecretsKey(t)
			hn := newHarness(t)
			hn.h.Credentials = lifecycletest.NewCredentialService(hn.db, modelconfig.DeleteConnectionsForCredential)
			now := time.Now()
			hn.mountDeviceProviders(t, &deviceProvider{pollError: tc.githubError}, &deviceProvider{pollError: tc.codexError}, func() time.Time { return now })

			for _, provider := range []string{"github", "codex"} {
				path := contractCredentials + "/" + provider + "/device"
				w := hn.do(http.MethodPost, path, map[string]string{"name": provider})
				var start struct {
					SessionID string `json:"sessionId"`
					Interval  int    `json:"interval"`
				}
				if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &start) != nil || start.SessionID == "" {
					t.Fatalf("%s start: %d %s", provider, w.Code, w.Body)
				}
				now = now.Add(time.Duration(start.Interval) * time.Second)
				poll := path + "/" + start.SessionID + "/poll"
				w = hn.do(http.MethodPost, poll, nil)
				if w.Code != http.StatusOK || w.Body.String() != `{"status":"`+tc.status+`"}` {
					t.Fatalf("%s poll: %d %s", provider, w.Code, w.Body)
				}
				if w := hn.do(http.MethodPost, poll, nil); w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), `"code":"device_login_session_not_found"`) {
					t.Fatalf("%s replay: %d %s", provider, w.Code, w.Body)
				}
			}
		})
	}
}
