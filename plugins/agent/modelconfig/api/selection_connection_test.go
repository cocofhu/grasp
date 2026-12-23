package api

import (
	"errors"
	"testing"

	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
)

func TestSessionSelectionRespectsConnectionAvailabilityAndEffort(t *testing.T) {
	cfg := modelrouting.Configuration{ID: "group", Backend: clicatalog.BackendCodex, State: modelrouting.RoutingActive, Binding: modelrouting.Binding{
		Kind: modelrouting.BindingConnection, ConnectionID: "provider", ModelID: "main", AuxiliaryModelIDs: []string{"review", "removed"},
	}}
	conn := modelrouting.Connection{ID: "provider", State: modelrouting.RoutingActive, Models: []modelrouting.Model{
		{ID: "main", ReasoningEfforts: []string{"quiet"}}, {ID: "review", ReasoningEfforts: []string{"deep"}},
	}}
	agent := &modelrouting.AgentBinding{Kind: modelrouting.BindingConfiguration, ConfigurationID: cfg.ID}
	selection := Selection{
		Configuration: func(id string) (modelrouting.Configuration, error) {
			if id != cfg.ID {
				return modelrouting.Configuration{}, errors.New("missing configuration")
			}
			return cfg, nil
		},
		Connection: func(id string) (modelrouting.Connection, error) {
			if id != conn.ID || id == "" {
				return modelrouting.Connection{}, errors.New("missing connection")
			}
			return conn, nil
		},
	}
	for _, tc := range []struct {
		model, effort, want string
		valid               bool
	}{
		{"main", "quiet", "", true},
		{"", "quiet", "", true},
		{"review", "deep", "review", true},
		{"review", "quiet", "", false},
		{"removed", "", "", false},
	} {
		group, model, effort, backend, err := selection.Accept(agent, "", tc.model, tc.effort)
		if (err == nil) != tc.valid {
			t.Fatalf("selection %+v: %v", tc, err)
		}
		if tc.valid && (group != cfg.ID || model != tc.want || effort != tc.effort || backend != cfg.Backend) {
			t.Errorf("stored %q %q %q %q", group, model, effort, backend)
		}
	}
	conn.ID = ""
	if _, _, _, _, err := selection.Accept(agent, "", "", "quiet"); err == nil {
		t.Error("missing provider allowed a saved effort")
	}
	for _, tc := range []struct{ group, model string }{{"", ""}, {"missing", ""}, {"group", "unbound"}, {"group", "review"}} {
		if tiers := selection.ConfiguredServiceTiers(tc.group, tc.model); tiers == nil || len(tiers) > 0 {
			t.Errorf("unavailable selection %+v offers tiers %#v", tc, tiers)
		}
	}
}
