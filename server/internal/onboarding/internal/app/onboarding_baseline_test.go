package app

import (
	"testing"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/nodereg"
	"github.com/cocofhu/grasp/internal/workflow"
)

func TestDefaultWorkflowEnvelopeHasDefaults(t *testing.T) {
	env, err := loadDefaultWorkflowEnvelope(func(raw []byte) (models.ExportEnvelope, error) {
		return workflow.ValidateImport(raw, nodereg.ValidateNodeTypes)
	})
	if err != nil {
		t.Fatal(err)
	}
	if env.Defaults == nil {
		t.Fatal("template defaults missing")
	}
}
