package modelrouting

import (
	"slices"
	"strings"

	"github.com/cocofhu/grasp/internal/clicatalog"
)

// FixedEffortBinding is an OpenCode connection whose levels come from the
// documented provider catalog. Official OpenCode keys use the generated catalog.
func FixedEffortBinding(backend string, connection *Connection) bool {
	return connection != nil && Backend(backend) == BackendOpenCode && providerForConnection(connection) != nil
}

// ReasoningEfforts returns only declared choices for adapters that apply a
// separate effort. Model identifiers remain opaque; their spelling grants no
// capabilities. Kimi Code and Cursor use their CLI shortlist; compatible connection
// adapters may take their levels from connection metadata.
func ReasoningEfforts(backend, modelID string, connection *Connection) []string {
	modelID = strings.TrimSpace(modelID)
	if modelID == "" || modelID == autoModelID {
		return nil
	}
	tool := Backend(backend)
	if tool == BackendOpenCode {
		if connection == nil {
			return OpenCodePlatformVariants(modelID)
		}
		return providerModelEfforts(connection, modelID)
	}
	if tool == BackendKimiCode || tool == BackendCursor {
		return cliModelEfforts(backend, modelID)
	}
	if tool != BackendCodex && tool != BackendDeepSeekHarness {
		return nil
	}
	if connection != nil {
		found := false
		for _, model := range connection.Models {
			if model.ID != modelID {
				continue
			}
			found = true
			if model.Capabilities.Reasoning != nil && !*model.Capabilities.Reasoning {
				return nil
			}
			if len(model.ReasoningEfforts) > 0 {
				return cleanEfforts(model.ReasoningEfforts)
			}
			break
		}
		if !found {
			return nil
		}
	}
	if tool == BackendCodex {
		return cliModelEfforts(backend, modelID)
	}
	return nil
}

// DefaultReasoningEffort is the level the tool itself runs a shortlisted
// model at when the session picks none; empty when its catalog does not say.
func DefaultReasoningEffort(backend, modelID string) string {
	modelID = strings.TrimSpace(modelID)
	for _, model := range clicatalog.Models(backend) {
		if model.ID == modelID {
			return model.DefaultEffort
		}
	}
	return ""
}

func cliModelEfforts(backend, modelID string) []string {
	for _, model := range clicatalog.Models(backend) {
		if model.ID == modelID || slices.Contains(model.Aliases, modelID) {
			return cleanEfforts(model.Efforts)
		}
	}
	return nil
}

func cleanEfforts(input []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, value := range input {
		value = strings.TrimSpace(value)
		if value != "" && !seen[value] {
			seen[value] = true
			out = append(out, value)
		}
	}
	return out
}
