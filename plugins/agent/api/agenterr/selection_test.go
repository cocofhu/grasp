package agenterr

import (
	"net/http"
	"testing"

	"github.com/cocofhu/grasp/internal/apperr"
)

func TestUnknownAgentSelection(t *testing.T) {
	err := NewAgentNotFound("missing")
	if err.Code != apperr.AgentNotFound || err.Status != http.StatusBadRequest || err.Params["agent"] != "missing" {
		t.Fatalf("unexpected agent selection error: %+v", err)
	}
}

func TestModelAndImportDiagnostics(t *testing.T) {
	for _, tt := range []struct {
		got  *apperr.Error
		code apperr.Code
	}{
		{NewModelNotInConfiguration(), apperr.ModelNotInConfiguration},
		{NewModelUnavailable(), apperr.ModelUnavailable},
		{NewConfigurationUnavailable(), apperr.ConfigurationUnavailable},
		{NewReasoningEffortUnavailable(), apperr.ReasoningEffortUnavailable},
		{UnsupportedImportSchema(4, 3), apperr.ImportSchemaUnsupported},
	} {
		if tt.got.Code != tt.code || tt.got.Status != http.StatusBadRequest || tt.got.Error() == "" {
			t.Errorf("want %s, got %+v", tt.code, tt.got)
		}
	}
	if params := UnsupportedImportSchema(4, 3).Params; params["version"] != 4 || params["supported"] != 3 {
		t.Errorf("wrong versions: %v", params)
	}
}
