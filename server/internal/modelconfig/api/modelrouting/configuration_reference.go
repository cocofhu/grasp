package modelrouting

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// AgentBinding selects saved configurations. Agent files, imports and API
// payloads must never carry credentials, provider options or model overrides.
type AgentBinding struct {
	Kind            BindingKind `json:"kind"`
	ConfigurationID string      `json:"configurationId"`
	// ConfigurationIDs is the ordered set available to an Agent. ConfigurationID
	// remains its explicit default; an omitted list is a single-group binding.
	ConfigurationIDs []string `json:"configurationIds,omitempty"`
	// AllConfigurations permits switching to any active saved configuration,
	// including configurations added later. ConfigurationID remains the default.
	AllConfigurations bool `json:"allConfigurations,omitempty"`
}

// Reject mixed bindings at the JSON boundary, including empty extra fields.
func (b *AgentBinding) UnmarshalJSON(data []byte) error {
	type wire AgentBinding
	var ref wire
	if err := decodeBinding(data, &ref); err != nil {
		return err
	}
	if err := ValidateConfigurationReference((*AgentBinding)(&ref)); err != nil {
		return err
	}
	*b = AgentBinding(ref)
	return nil
}

// A concrete binding cannot embed configuration references.
func (b *Binding) UnmarshalJSON(data []byte) error {
	type wire Binding
	return decodeBinding(data, (*wire)(b))
}

func decodeBinding(data []byte, out any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	return d.Decode(out)
}

// ValidateConfigurationReference checks the only model source an Agent may use.
// Concrete platform/connection bindings live inside saved configurations.
func ValidateConfigurationReference(binding *AgentBinding) error {
	if binding == nil {
		return fmt.Errorf("select a model configuration before running this Agent")
	}
	if binding.Kind != BindingConfiguration || strings.TrimSpace(binding.ConfigurationID) == "" || binding.ConfigurationID != strings.TrimSpace(binding.ConfigurationID) {
		return fmt.Errorf("Agent model binding must reference a saved model configuration; select a model configuration")
	}
	if binding.AllConfigurations && len(binding.ConfigurationIDs) != 0 {
		return fmt.Errorf("Agent allConfigurations cannot be combined with configurationIds")
	}
	seen := map[string]bool{}
	for _, id := range binding.ConfigurationIDs {
		if id == "" || id != strings.TrimSpace(id) || seen[id] {
			return fmt.Errorf("Agent model configuration IDs must be nonempty and unique")
		}
		seen[id] = true
	}
	if len(binding.ConfigurationIDs) > 0 && !seen[binding.ConfigurationID] {
		return fmt.Errorf("Agent default model configuration must be in configurationIds")
	}
	return nil
}

// ConfigurationIDs returns explicitly bound groups in display order, including
// the default. Dynamic alternatives from AllConfigurations require a live list
// of saved configurations and are not expanded here.
func ConfigurationIDs(binding *AgentBinding) []string {
	if binding == nil {
		return nil
	}
	if len(binding.ConfigurationIDs) > 0 {
		return append([]string(nil), binding.ConfigurationIDs...)
	}
	if binding.ConfigurationID != "" {
		return []string{binding.ConfigurationID}
	}
	return nil
}

func HasConfiguration(binding *AgentBinding, id string) bool {
	if binding != nil && binding.Kind == BindingConfiguration && binding.AllConfigurations && strings.TrimSpace(id) != "" && id == strings.TrimSpace(id) {
		return true
	}
	for _, configured := range ConfigurationIDs(binding) {
		if configured == id {
			return true
		}
	}
	return false
}

// ConfigurationReference constructs a single execution route, without carrying
// the Agent's unrelated alternatives into an execution fingerprint.
func ConfigurationReference(id string) *AgentBinding {
	return &AgentBinding{Kind: BindingConfiguration, ConfigurationID: id}
}
