package handlers_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	credential "github.com/cocofhu/grasp/plugins/agent/credentials"
	credentialapi "github.com/cocofhu/grasp/plugins/agent/credentials/api"
	"github.com/cocofhu/grasp/plugins/agent/lifecycle/lifecycletest"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig"
)

const contractCredentials = "/api/installation/credentials"

func TestM4CredentialOperationsHTTPContract(t *testing.T) {
	setSecretsKey(t)
	hn := newHarness(t)
	hn.h.Credentials = lifecycletest.NewCredentialService(hn.db, modelconfig.DeleteConnectionsForCredential)
	contract := newM4HTTPContract(t, hn)

	for _, provider := range []string{"github", "codex"} {
		url := contractCredentials + "/" + provider + "/device"
		contract.request(provider+"_disabled_status", http.MethodGet, url, nil, http.StatusOK)
		contract.request(provider+"_disabled_start", http.MethodPost, url, map[string]any{"name": "Disabled"}, http.StatusNotFound)
		contract.request(provider+"_disabled_poll", http.MethodPost, url+"/missing/poll", nil, http.StatusNotFound)
		contract.request(provider+"_disabled_cancel", http.MethodDelete, url+"/missing", nil, http.StatusNotFound)
	}

	startTime := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	var githubProvider deviceProvider
	github := newDeviceGitHub(t, &githubProvider)
	githubFlow := credential.NewGitHubDeviceFlow(hn.credentials(), func() string { return "fixture-client" }, github.URL, github.URL)
	githubClock := startTime
	githubFlow.SetClock(func() time.Time { return githubClock })
	hn.useDeviceFlows(t, githubFlow, nil)
	githubID := characterizeCredentialDevice(t, contract, "github", "ghd-", "https://github.com/login/device", &githubClock, &githubProvider.authorized)

	var codexProvider deviceProvider
	openAI := newDeviceOpenAI(t, &codexProvider)
	codexFlow := credential.NewCodexDeviceFlow(hn.credentials(), openAI.URL)
	codexClock := startTime
	codexFlow.SetClock(func() time.Time { return codexClock })
	hn.useDeviceFlows(t, githubFlow, codexFlow)
	codexID := characterizeCredentialDevice(t, contract, "codex", "cxd-", openAI.URL+"/codex/device", &codexClock, &codexProvider.authorized)

	closedProvider := newDeviceOpenAI(t, &deviceProvider{disabled: true})
	hn.useDeviceFlows(t, githubFlow, credential.NewCodexDeviceFlow(hn.credentials(), closedProvider.URL))
	contract.request("codex_upstream_disabled", http.MethodPost, contractCredentials+"/codex/device", map[string]any{"name": "Provider disabled"}, http.StatusConflict)

	contract.request("revoke_missing", http.MethodPost, contractCredentials+"/missing/revoke", nil, http.StatusNotFound)
	contract.request("clear_missing", http.MethodDelete, contractCredentials+"/missing", nil, http.StatusNotFound)
	contract.request("remove_missing", http.MethodDelete, contractCredentials+"/missing/account", nil, http.StatusNotFound)
	contract.request("revoke", http.MethodPost, contractCredentials+"/"+githubID+"/revoke", nil, http.StatusOK)
	revoked, err := hn.h.Credentials.Get(githubID)
	if err != nil || revoked.Enabled || revoked.RevokedAt == nil || revoked.SecretRevision != 2 {
		t.Fatalf("revoked credential = %+v, %v", revoked, err)
	}
	contract.request("clear", http.MethodDelete, contractCredentials+"/"+githubID, nil, http.StatusOK)
	cleared, err := hn.h.Credentials.Get(githubID)
	if err != nil || !cleared.Enabled || cleared.Configured || cleared.RevokedAt != nil || cleared.SecretRevision != 3 {
		t.Fatalf("cleared credential = %+v, %v", cleared, err)
	}
	contract.request("remove", http.MethodDelete, contractCredentials+"/"+codexID+"/account", nil, http.StatusOK)
	contract.request("remove_again", http.MethodDelete, contractCredentials+"/"+codexID+"/account", nil, http.StatusNotFound)
	listed := contract.request("final_list", http.MethodGet, contractCredentials, nil, http.StatusOK).(map[string]any)
	items := listed["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("credential list should contain only the cleared account, got %v", items)
	}
	normalizeCredentialContractView(t, items[0].(map[string]any), cleared)

	for name, response := range contract.responses {
		body, err := json.Marshal(response)
		if err != nil {
			t.Fatal(err)
		}
		for _, secret := range []string{"dc-secret", "dev-secret", "gho_handler_token", "rt-handler-secret"} {
			if strings.Contains(string(body), secret) {
				t.Fatalf("%s exposed a fixture secret", name)
			}
		}
	}
	contract.assertGolden("credential_operations_m4_contract.json")
}

func characterizeCredentialDevice(t *testing.T, contract *m4HTTPContract, provider, idPrefix, verifyURL string, clock *time.Time, authorized *atomic.Bool) string {
	t.Helper()
	url := contractCredentials + "/" + provider + "/device"
	contract.request(provider+"_enabled", http.MethodGet, url, nil, http.StatusOK)
	contract.request(provider+"_blank_name", http.MethodPost, url, map[string]any{"name": ""}, http.StatusBadRequest)
	contract.request(provider+"_missing_target", http.MethodPost, url, map[string]any{"credentialId": "missing"}, http.StatusNotFound)
	start := contract.request(provider+"_start", http.MethodPost, url, map[string]any{"name": provider + " fixture"}, http.StatusOK).(map[string]any)
	sessionID := normalizeCredentialDeviceStart(t, start, idPrefix, verifyURL)
	pollURL := url + "/" + sessionID + "/poll"
	*clock = clock.Add(6 * time.Second)
	contract.request(provider+"_pending", http.MethodPost, pollURL, nil, http.StatusOK)
	authorized.Store(true)
	*clock = clock.Add(6 * time.Second)
	completed := contract.request(provider+"_complete", http.MethodPost, pollURL, nil, http.StatusOK).(map[string]any)
	view := completed["credential"].(map[string]any)
	id := view["id"].(string)
	stored, err := contract.harness.h.Credentials.Get(id)
	if err != nil || !stored.Configured || !stored.Enabled || stored.SecretRevision != 1 {
		t.Fatalf("completed credential = %+v, %v", stored, err)
	}
	normalizeCredentialContractView(t, view, stored)
	contract.request(provider+"_finished", http.MethodPost, pollURL, nil, http.StatusNotFound)

	cancel := contract.request(provider+"_start_cancel", http.MethodPost, url, map[string]any{"name": provider + " cancel"}, http.StatusOK).(map[string]any)
	cancelID := normalizeCredentialDeviceStart(t, cancel, idPrefix, verifyURL)
	cancelURL := url + "/" + cancelID
	contract.request(provider+"_cancel", http.MethodDelete, cancelURL, nil, http.StatusOK)
	contract.request(provider+"_cancel_again", http.MethodDelete, cancelURL, nil, http.StatusOK)
	contract.request(provider+"_poll_cancelled", http.MethodPost, cancelURL+"/poll", nil, http.StatusNotFound)
	return id
}

func normalizeCredentialDeviceStart(t *testing.T, body map[string]any, idPrefix, verifyURL string) string {
	t.Helper()
	id, ok := body["sessionId"].(string)
	if !ok || !strings.HasPrefix(id, idPrefix) || len(id) == len(idPrefix) || body["verificationUri"] != verifyURL {
		t.Fatalf("unexpected device session: %v", body)
	}
	body["sessionId"] = "<device-session-id>"
	if strings.HasPrefix(verifyURL, "http://127.0.0.1:") {
		body["verificationUri"] = "<local-device-server>/codex/device"
	}
	return id
}

func normalizeCredentialContractView(t *testing.T, body map[string]any, view credentialapi.CredentialView) {
	t.Helper()
	if view.ID == "" || body["id"] != view.ID {
		t.Fatalf("credential does not describe its persisted row: %v", body)
	}
	body["id"] = "<persisted-credential-id>"
	for _, field := range []struct {
		name string
		at   time.Time
	}{{"createdAt", view.CreatedAt}, {"updatedAt", view.UpdatedAt}} {
		raw, ok := body[field.name].(string)
		got, err := time.Parse(time.RFC3339Nano, raw)
		if !ok || err != nil || !got.Truncate(time.Microsecond).Equal(field.at) || got.IsZero() {
			t.Fatalf("%s = %v, persisted %s", field.name, body[field.name], field.at)
		}
		body[field.name] = "<persisted-request-time>"
	}
}
