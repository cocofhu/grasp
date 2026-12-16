package handlers

import (
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/models"
)

func TestExportSessionHandoff(t *testing.T) {
	for _, key := range []string{models.OutputHandoff, "outcome_handoff"} {
		var b strings.Builder
		writeStateRun(&b, models.StateRun{Outputs: map[string]any{key: "check build"}, McpCalls: []models.McpCall{{Tool: "list_artifacts"}}}, nil, nil)
		if !strings.Contains(b.String(), "-- Handoff (agent) --\ncheck build") || !strings.Contains(b.String(), "list_artifacts") {
			t.Fatalf("export %s: %s", key, b.String())
		}
	}
}
