package modelrouting

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestBindingJSONSeparatesReferencesAndProviders(t *testing.T) {
	for _, extra := range []string{
		`"credentialId":"account"`, `"connectionId":"source"`, `"modelId":"override"`,
		`"auxiliaryModelIds":["other"]`, `"toolSettings":{"modelRoles":{"fast":"override"}}`,
		`"toolSettings":{"routeProfile":"override"}`, `"toolSettings":{}`, `"credentialId":""`,
	} {
		data := []byte(`{"kind":"configuration","configurationId":"daily",` + extra + `}`)
		if err := json.Unmarshal(data, new(AgentBinding)); err == nil {
			t.Errorf("Agent accepted concrete field %s", extra)
		}
	}
	for _, extra := range []string{`"configurationId":"recursive"`, `"configurationIds":["other"]`, `"allConfigurations":true`} {
		data := []byte(`{"kind":"platform","credentialId":"account",` + extra + `}`)
		if err := json.Unmarshal(data, new(Binding)); err == nil {
			t.Errorf("concrete binding accepted reference field %s", extra)
		}
	}
}

func TestAgentConfigurationReference(t *testing.T) {
	for _, binding := range []*AgentBinding{
		nil, {}, {Kind: "inherit"}, {Kind: "platform"}, {Kind: "connection"},
		{Kind: "configuration"}, {Kind: "configuration", ConfigurationID: "  "},
	} {
		if err := ValidateConfigurationReference(binding); err == nil {
			t.Errorf("invalid Agent configuration reference accepted: %+v", binding)
		}
	}
	if err := ValidateConfigurationReference(&AgentBinding{Kind: "configuration", ConfigurationID: "daily"}); err != nil {
		t.Fatal(err)
	}
}

func TestAgentConfigurationSetHasExplicitDefaultAndStableOrder(t *testing.T) {
	ref := &AgentBinding{Kind: "configuration", ConfigurationID: "codex", ConfigurationIDs: []string{"claude", "codex", "opencode"}}
	if err := ValidateConfigurationReference(ref); err != nil {
		t.Fatal(err)
	}
	ids := ConfigurationIDs(ref)
	if !reflect.DeepEqual(ids, []string{"claude", "codex", "opencode"}) || !HasConfiguration(ref, "opencode") || HasConfiguration(ref, "other") {
		t.Fatalf("configuration set: %v", ids)
	}
	ids[0] = "mutated"
	if ref.ConfigurationIDs[0] != "claude" {
		t.Fatal("returned IDs alias saved binding")
	}
	for _, ids := range [][]string{{"claude"}, {"codex", "codex"}, {"codex", ""}, {"codex", " claude"}} {
		bad := *ref
		bad.ConfigurationIDs = ids
		if err := ValidateConfigurationReference(&bad); err == nil {
			t.Fatalf("invalid list accepted: %v", ids)
		}
	}
	if got := ConfigurationIDs(ConfigurationReference("single")); !reflect.DeepEqual(got, []string{"single"}) {
		t.Fatalf("single binding: %v", got)
	}
	if ConfigurationIDs(nil) != nil || HasConfiguration(nil, "any") {
		t.Fatal("empty binding has configurations")
	}
}

func TestAllConfigurationsKeepsExplicitDefaultAndConcreteRoutes(t *testing.T) {
	ref := &AgentBinding{Kind: "configuration", ConfigurationID: "daily", AllConfigurations: true}
	if err := ValidateConfigurationReference(ref); err != nil {
		t.Fatal(err)
	}
	if !HasConfiguration(ref, "added-later") || HasConfiguration(ref, "") || HasConfiguration(ref, " padded ") {
		t.Fatal("all configurations must authorize nonempty saved IDs")
	}
	if got := ConfigurationIDs(ref); !reflect.DeepEqual(got, []string{"daily"}) {
		t.Fatalf("dynamic alternatives replaced the explicit default: %v", got)
	}
	for _, bad := range []AgentBinding{
		{Kind: "configuration", AllConfigurations: true},
		{Kind: "configuration", ConfigurationID: "daily", AllConfigurations: true, ConfigurationIDs: []string{"daily"}},
		{Kind: "platform", ConfigurationID: "daily", AllConfigurations: true},
	} {
		if err := ValidateConfigurationReference(&bad); err == nil {
			t.Fatalf("invalid all-configurations reference accepted: %+v", bad)
		}
	}
	if HasConfiguration(&AgentBinding{Kind: "platform", AllConfigurations: true}, "other") {
		t.Fatal("concrete binding granted configuration access")
	}
	selected := ConfigurationReference("added-later")
	if selected.AllConfigurations || len(selected.ConfigurationIDs) != 0 || selected.ConfigurationID != "added-later" {
		t.Fatal("execution reference retained dynamic alternatives")
	}
}
