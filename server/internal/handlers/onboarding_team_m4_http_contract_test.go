package handlers_test

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/modelconfig"
	"github.com/cocofhu/grasp/internal/onboarding"
	onboardingapi "github.com/cocofhu/grasp/internal/onboarding/api"
	"github.com/cocofhu/grasp/internal/workspace"
	"github.com/google/uuid"
)

func TestM4OnboardingHTTPContract(t *testing.T) {
	setSecretsKey(t)
	hn := newHarness(t)
	contract := newM4HTTPContract(t, hn)
	const path = "/api/workspace/bootstrap-onboarding"

	contract.record("anonymous", hn.doWithCookie(http.MethodPost, path, map[string]any{}, ""), http.StatusUnauthorized)
	service := hn.h.Onboarding
	hn.h.Onboarding = nil
	contract.request("service_unavailable", http.MethodPost, path, map[string]any{}, http.StatusInternalServerError)
	hn.h.Onboarding = service
	contract.request("invalid_body", http.MethodPost, path, 1, http.StatusBadRequest)
	contract.request("missing_model", http.MethodPost, path, map[string]any{}, http.StatusBadRequest)
	contract.request("unknown_model", http.MethodPost, path, map[string]any{"modelConfigurationId": "no-such-model"}, http.StatusBadRequest)

	seedOnboardingModel(t, hn)
	contract.request("invalid_team", http.MethodPost, path, map[string]any{
		"modelConfigurationId": "model-onboarding",
		"agents":               []map[string]string{{"templateId": "implement"}},
	}, http.StatusBadRequest)
	request := map[string]any{"modelConfigurationId": "model-onboarding", "language": "en"}
	first := contract.request("publish", http.MethodPost, path, request, http.StatusOK).(map[string]any)
	retry := contract.request("idempotent", http.MethodPost, path, request, http.StatusOK).(map[string]any)
	id, ok := first["workflowId"].(string)
	_, idErr := uuid.Parse(id)
	if !ok || idErr != nil || retry["workflowId"] != id {
		t.Fatalf("workflow identity invalid: %v, retry %v", first, retry)
	}
	if workflow, ok := hn.h.WF.Get(id); !ok || workflow.ID != id {
		t.Fatalf("published workflow %q not found", id)
	}
	if names, ok := first["agentIds"].([]any); !ok || len(names) != 4 || !reflect.DeepEqual(names, retry["agentIds"]) {
		t.Fatalf("agents = %#v, retry %#v", names, retry["agentIds"])
	}
	first["workflowId"] = "<published-workflow>"
	retry["workflowId"] = "<published-workflow>"
	contract.assertGolden("onboarding_m4_contract.json")
}

func TestM4TeamHTTPContract(t *testing.T) {
	setSecretsKey(t)
	hn := newHarness(t)
	contract := newM4HTTPContract(t, hn)
	const path = "/api/agent-teams/bootstrap"
	const missing = path + "/unknown-session"

	contract.record("anonymous", hn.doWithCookie(http.MethodPost, path, map[string]any{}, ""), http.StatusUnauthorized)
	contract.request("unavailable_create", http.MethodPost, path, map[string]any{}, http.StatusServiceUnavailable)
	contract.request("unavailable_get", http.MethodGet, missing, nil, http.StatusServiceUnavailable)
	contract.request("unavailable_retry", http.MethodPost, missing+"/retry", nil, http.StatusServiceUnavailable)

	seedOnboardingModel(t, hn)
	models := onboarding.NewModelSelection(modelconfig.NewConfigurations(hn.db), modelconfig.NewConnections(hn.db).Resolve)
	team := onboarding.NewTeam(workspace.New(hn.db), hn.agents, models)
	hn.h.Team = team
	contract.request("malformed", http.MethodPost, path, 1, http.StatusBadRequest)
	contract.request("missing_prefix", http.MethodPost, path, map[string]any{}, http.StatusBadRequest)
	contract.request("missing_model", http.MethodPost, path, map[string]any{"prefix": "Pilot"}, http.StatusBadRequest)
	contract.request("missing_get", http.MethodGet, missing, nil, http.StatusNotFound)
	contract.request("missing_retry", http.MethodPost, missing+"/retry", nil, http.StatusNotFound)
	input := map[string]any{"prefix": " Pilot ", "modelConfigurationId": "model-onboarding"}

	before := time.Now()
	response := hn.do(http.MethodPost, path, input)
	if response.Code != http.StatusAccepted {
		t.Fatalf("bootstrap status = %d: %s", response.Code, response.Body)
	}
	var initial onboardingapi.TeamBootstrapSession
	if err := json.Unmarshal(response.Body.Bytes(), &initial); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(initial.ID, "team-") || len(initial.ID) != len("team-12345678-123") || initial.Prefix != "Pilot" {
		t.Fatalf("initial team identity = %v", initial)
	}
	observed := waitM4TeamReady(t, team, initial.ID)
	readyPath := path + "/" + observed.ID
	body := contract.request("ready", http.MethodGet, readyPath, nil, http.StatusOK).(map[string]any)
	after := time.Now()
	if body["id"] != observed.ID || body["status"] != "ready" {
		t.Fatalf("team HTTP identity or state = %v", body)
	}
	body["id"] = "<team-session>"
	m4HTTPRequestTime(t, body, "createdAt", observed.CreatedAt, before, after)
	m4HTTPRequestTime(t, body, "updatedAt", observed.UpdatedAt, before, after)
	for _, entry := range body["events"].([]any) {
		event := entry.(map[string]any)
		at, err := time.Parse(time.RFC3339Nano, event["at"].(string))
		if err != nil || at.Before(before.Truncate(time.Second)) || at.After(after) {
			t.Fatalf("event time = %#v, request [%s, %s]", event["at"], before, after)
		}
		event["at"] = "<request-time>"
		event["message"] = strings.ReplaceAll(event["message"].(string), observed.ID, "<team-session>")
	}
	contract.request("ready_cannot_retry", http.MethodPost, readyPath+"/retry", nil, http.StatusBadRequest)
	contract.request("agent_conflict", http.MethodPost, path, input, http.StatusConflict)
	contract.assertGolden("team_m4_contract.json")
}

func waitM4TeamReady(t *testing.T, team onboardingapi.Team, id string) onboardingapi.TeamBootstrapSession {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		session, err := team.GetSession(id)
		if err != nil {
			t.Fatal(err)
		}
		switch session.Status {
		case onboardingapi.TeamSessionReady:
			return session
		case onboardingapi.TeamSessionFailed:
			t.Fatalf("team fixture failed: %s", session.Error)
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("team %s never became ready", id)
	return onboardingapi.TeamBootstrapSession{}
}
