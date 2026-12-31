package app

import (
	"encoding/base64"
	"encoding/json"

	"github.com/cocofhu/grasp/plugins/agent/catalog/api/profile"
)

// Charge the complete saved snapshot, including files from earlier uploads.
// The Runner allows 96 MiB for a binding. Leave 8 MiB for generated client
// settings, resolved credentials, runtime variables and platform tool schemas.
const (
	maxAgentFileBytes    = 64 << 20
	maxAgentEncodedBytes = 88 << 20
)

type agentConfigBudget struct {
	entries, raw, encoded int
}

func (b *agentConfigBudget) addMetadata(size int) error {
	if size > maxAgentZIPMetadataBytes {
		return profile.ErrAgentConfigTooLarge
	}
	b.encoded += base64.StdEncoding.EncodedLen(size)
	return nil
}

func (b *agentConfigBudget) addFile(path string, size int) error {
	b.entries++
	b.raw += size
	if b.entries > maxAgentZIPEntries || b.raw > maxAgentFileBytes {
		return profile.ErrAgentConfigTooLarge
	}
	// Account for JSON escaping, per-file padding and the optional executable flag.
	name, _ := json.Marshal(path)
	b.encoded += len(name) + len(`{"name":,"data":"","exec":true},`) + base64.StdEncoding.EncodedLen(size)
	if b.encoded > maxAgentEncodedBytes {
		return profile.ErrAgentConfigTooLarge
	}
	return nil
}
