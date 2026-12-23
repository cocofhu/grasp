package agenterr

import (
	"net/http"
	"testing"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	agentcodes "github.com/cocofhu/grasp/plugins/agent/api/errcodes"
)

func TestUnknownAgentSelection(t *testing.T) {
	err := NewAgentNotFound("missing")
	if err.Code != agentcodes.AgentNotFound || err.Status != http.StatusBadRequest || err.Params["agent"] != "missing" {
		t.Fatalf("unexpected agent selection error: %+v", err)
	}
}

func TestModelAndImportDiagnostics(t *testing.T) {
	for _, tt := range []struct {
		got  *apperr.Error
		code apperr.Code
	}{
		{NewModelNotInConfiguration(), agentcodes.ModelNotInConfiguration},
		{NewModelUnavailable(), agentcodes.ModelUnavailable},
		{NewConfigurationUnavailable(), agentcodes.ConfigurationUnavailable},
		{NewReasoningEffortUnavailable(), agentcodes.ReasoningEffortUnavailable},
		{UnsupportedImportSchema(4, 3), agentcodes.ImportSchemaUnsupported},
	} {
		if tt.got.Code != tt.code || tt.got.Status != http.StatusBadRequest || tt.got.Error() == "" {
			t.Errorf("want %s, got %+v", tt.code, tt.got)
		}
	}
	if params := UnsupportedImportSchema(4, 3).Params; params["version"] != 4 || params["supported"] != 3 {
		t.Errorf("wrong versions: %v", params)
	}
}
