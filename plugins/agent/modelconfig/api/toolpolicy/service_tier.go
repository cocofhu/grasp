package toolpolicy

import (
	"net/url"
	"slices"
	"strings"

	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
)

const (
	serviceTierHTTPS = "https"
	openAIModelO3    = "o3"
)

// ServiceTiers reports the speed tiers available for this exact model and route.
func ServiceTiers(toolID, modelID string, connection *modelrouting.Connection) []string {
	backend := clicatalog.Backend(strings.TrimSpace(toolID))
	modelID = strings.TrimSpace(modelID)
	if modelID == "" || modelID == autoModelID {
		return nil
	}
	if connection != nil {
		if backend == clicatalog.BackendCodex {
			return ConnectionModelServiceTiers(*connection)[modelID]
		}
		return nil
	}
	if backend != clicatalog.BackendCodex && backend != clicatalog.BackendCursor {
		return nil
	}
	for _, model := range clicatalog.Models(string(backend)) {
		if model.ID == modelID {
			return slices.Clone(model.ServiceTiers)
		}
	}
	return nil
}

// ConnectionModelServiceTiers lists the speed tiers Grasp's Codex adapter can
// send for the configured models on the official OpenAI Responses endpoint.
func ConnectionModelServiceTiers(connection modelrouting.Connection) map[string][]string {
	if connection.State != modelrouting.RoutingActive || connection.Protocol != modelrouting.ProtocolResponses || connection.Auth.Scheme != modelrouting.AuthBearer {
		return nil
	}
	base, err := url.Parse(strings.TrimSpace(connection.BaseURL))
	if err != nil || base.Scheme != serviceTierHTTPS || base.User != nil || base.RawQuery != "" || base.ForceQuery || base.Fragment != "" {
		return nil
	}
	if !strings.EqualFold(base.Hostname(), "api.openai.com") || (base.Port() != "" && base.Port() != "443") || strings.TrimRight(base.EscapedPath(), "/") != "/v1" {
		return nil
	}
	tiers := make(map[string][]string)
	for _, model := range connection.Models {
		// https://openai.com/api-fast-mode/
		switch model.ID {
		case "gpt-6.3-astra", "gpt-6.2-sol", "gpt-6.2-astra", "gpt-6.1-sol", "gpt-6.1-terra", "gpt-6-astra", "gpt-6-sol", "gpt-6-luna",
			"gpt-5.6-sol", "gpt-5.6-terra", "gpt-5.6-luna", "gpt-5.5", "gpt-5.4", "gpt-5.4-mini",
			"gpt-5.2", "gpt-5.1", "gpt-5", "gpt-5-mini", "gpt-5.1-codex", "gpt-5-codex",
			"gpt-4.1", "gpt-4.1-mini", "gpt-4.1-nano",
			"gpt-4o", "gpt-4o-2024-11-20", "gpt-4o-2024-08-06", "gpt-4o-2024-05-13", "gpt-4o-mini",
			openAIModelO3, "o4-mini":
			tiers[model.ID] = []string{"fast"}
		}
	}
	return tiers
}
