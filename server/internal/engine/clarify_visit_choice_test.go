package engine

import (
	"testing"

	"github.com/cocofhu/grasp/internal/models"
)

func clarifyConversation(t *testing.T, eng *Engine, runID string) models.ReactConversation {
	t.Helper()
	var conv models.ReactConversation
	if err := eng.db.Where("run_id = ? AND node_id = ?", runID, "clarify").
		Order("iteration desc, id desc").First(&conv).Error; err != nil {
		t.Fatal(err)
	}
	return conv
}

// writeVisitChoice mirrors the columns the visit model API stores.
func writeVisitChoice(t *testing.T, eng *Engine, id uint, configurationID, modelID string, set bool, effort, tier string) {
	t.Helper()
	if err := eng.db.Model(&models.ReactConversation{}).Where("id = ?", id).Updates(map[string]any{
		"current_configuration_id": configurationID,
		"current_model_id":         modelID,
		"current_model_set":        set,
		"current_reasoning_effort": effort,
		"current_service_tier":     tier,
		"model_notice":             "",
	}).Error; err != nil {
		t.Fatal(err)
	}
}

func TestClarifyReplyKeepsVisitChoiceSavedDuringTheTurn(t *testing.T) {
	c := newClarifyFixture(t)
	conv := clarifyConversation(t, c.eng, c.runID)
	writeVisitChoice(t, c.eng, conv.ID, "group", "gpt-6.2-astra", true, "high", "fast")

	c.holdTurns()
	c.send(t, "first question")
	c.waitReplyStarted(t)
	writeVisitChoice(t, c.eng, conv.ID, "", "", true, "", "")
	c.release(t)

	got := clarifyConversation(t, c.eng, c.runID)
	if got.CurrentConfigurationID != "" || got.CurrentModelID != "" || !got.CurrentModelSet ||
		got.CurrentReasoningEffort != "" || got.CurrentServiceTier != "" {
		t.Fatalf("next-turn choice after the reply = %+v; want the choice saved while the reply ran", got)
	}
	if n := len(got.Messages); n == 0 || got.Messages[n-1].Role != models.ReactMessageRoleAgent {
		t.Fatalf("reply was not recorded: %+v", got.Messages)
	}
}

func TestClarifyReplyKeepsVisitChoiceWhenNothingChanged(t *testing.T) {
	c := newClarifyFixture(t)
	conv := clarifyConversation(t, c.eng, c.runID)
	writeVisitChoice(t, c.eng, conv.ID, "group", "gpt-6.2-astra", true, "high", "fast")

	c.holdTurns()
	c.send(t, "first question")
	c.waitReplyStarted(t)
	c.release(t)

	got := clarifyConversation(t, c.eng, c.runID)
	if got.CurrentConfigurationID != "group" || got.CurrentModelID != "gpt-6.2-astra" || !got.CurrentModelSet ||
		got.CurrentReasoningEffort != "high" || got.CurrentServiceTier != "fast" {
		t.Fatalf("next-turn choice after the reply = %+v; want the unchanged choice", got)
	}
}
