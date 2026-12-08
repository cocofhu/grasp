package visitmodel

import (
	"net/http"
	"slices"
	"strings"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/modelconfig"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"gorm.io/gorm"
)

func serviceTierUnavailable() error {
	return apperr.New(http.StatusBadRequest, apperr.ServiceTierUnavailable, "the selected model does not support this speed tier", nil)
}

// ConfiguredServiceTiers never returns nil so API views always carry a list.
func ConfiguredServiceTiers(db *gorm.DB, configurationID, modelID string) []string {
	if db == nil || strings.TrimSpace(configurationID) == "" {
		return []string{}
	}
	configuration, err := modelconfig.NewConfigurations(db).Get(configurationID)
	if err != nil || configuration.State != modelrouting.RoutingActive {
		return []string{}
	}
	binding := configuration.Binding
	modelID = strings.TrimSpace(modelID)
	if modelID == "" {
		modelID = strings.TrimSpace(binding.ModelID)
	}
	if !modelrouting.AcceptsConfiguredModel(binding, modelID) {
		return []string{}
	}
	var connection *modelrouting.Connection
	switch binding.Kind {
	case modelrouting.BindingConnection:
		loaded, err := modelconfig.NewConnections(db).Get(binding.ConnectionID)
		if err != nil {
			return []string{}
		}
		connection = &loaded
	case modelrouting.BindingPlatform:
	default:
		return []string{}
	}
	if tiers := modelrouting.ServiceTiers(string(configuration.Backend), modelID, connection); tiers != nil {
		return tiers
	}
	return []string{}
}

// ResolveServiceTier applies an optional request to the stored tier. Nil keeps
// the stored tier while the model still offers it; empty is the standard tier.
func ResolveServiceTier(stored string, requested *string, tiers []string) (string, error) {
	tier := strings.TrimSpace(stored)
	if requested != nil {
		tier = strings.TrimSpace(*requested)
		if tier != "" && !slices.Contains(tiers, tier) {
			return "", serviceTierUnavailable()
		}
	}
	if !slices.Contains(tiers, tier) {
		tier = ""
	}
	return tier, nil
}

// AcceptServiceTier validates an optional speed selection without changing the
// chosen model or reasoning effort. The standard tier is valid for every tool.
func AcceptServiceTier(db *gorm.DB, configurationID, modelID, tier string) error {
	_, err := ResolveServiceTier("", &tier, ConfiguredServiceTiers(db, configurationID, modelID))
	return err
}
