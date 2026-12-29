package handlers_test

import (
	"net/http"
	"reflect"
	"testing"

	"github.com/cocofhu/grasp/plugins/agent/onboarding"
)

func TestM4OnboardingHTTPContract(t *testing.T) {
	setSecretsKey(t)
	hn := newOnboardingHTTPHarness(t)
	contract := newM4HTTPContract(t, hn)
	const path = "/api/installation/bootstrap-onboarding"

	contract.record("anonymous", hn.doWithCookie(http.MethodPost, path, map[string]any{}, ""), http.StatusUnauthorized)
	service := hn.h.Onboarding
	hn.h.Onboarding = nil
	contract.request("service_unavailable", http.MethodPost, path, map[string]any{}, http.StatusInternalServerError)
	hn.h.Onboarding = service
	contract.request("invalid_body", http.MethodPost, path, 1, http.StatusBadRequest)
	contract.request("missing_model", http.MethodPost, path, map[string]any{}, http.StatusBadRequest)
	contract.request("unknown_model", http.MethodPost, path, map[string]any{"modelConfigurationId": "no-such-model"}, http.StatusBadRequest)

	seedOnboardingModel(t, hn)
	request := map[string]any{"modelConfigurationId": "model-onboarding", "language": "en"}
	first := contract.request("provision", http.MethodPost, path, request, http.StatusOK).(map[string]any)
	retry := contract.request("idempotent", http.MethodPost, path, request, http.StatusOK).(map[string]any)
	if first["defaultAgentId"] != onboarding.DefaultAgentName || !reflect.DeepEqual(first, retry) {
		t.Fatalf("changed bootstrap result: %v, retry %v", first, retry)
	}
	if agents, listErr := hn.agents.List(); listErr != nil || len(agents) != 1 || agents[0].Name != onboarding.DefaultAgentName {
		t.Fatalf("expected one Assistant, got %+v", agents)
	}

	contract.assertGolden("onboarding_m4_contract.json")
}
