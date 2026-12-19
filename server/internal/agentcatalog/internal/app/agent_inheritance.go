package app

import (
	"encoding/json"

	"github.com/cocofhu/grasp/internal/agentcatalog/api/profile"
)

// A missing inheritance switch uses the installation default. Explicit false is
// a local configuration choice and is always preserved when saving/exporting.
func (c *agentConfig) UnmarshalJSON(data []byte) error {
	type plain agentConfig
	next := plain{InheritModel: true}
	if err := json.Unmarshal(data, &next); err != nil {
		return err
	}
	*c = agentConfig(next)
	return nil
}

func (e *agentExportJSON) UnmarshalJSON(data []byte) error {
	if err := profile.RejectEmojiIdentity(data); err != nil {
		return err
	}
	if err := profile.RejectUnknownIconFields(data); err != nil {
		return err
	}
	type plain agentExportJSON
	next := plain{InheritModel: true}
	if err := json.Unmarshal(data, &next); err != nil {
		return err
	}
	if err := profile.ValidateAgentIcon(next.Icon); err != nil {
		return err
	}
	*e = agentExportJSON(next)
	return nil
}
