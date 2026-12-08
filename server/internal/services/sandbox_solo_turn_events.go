package services

import (
	"encoding/json"
	"errors"

	"github.com/cocofhu/grasp/internal/artifact"
	"github.com/cocofhu/grasp/internal/chatsession"
	"github.com/cocofhu/grasp/internal/models"
)

func (c *soloChat) publish(event string, payload map[string]any) {
	keep := chatsession.KeepNone
	switch event {
	case chatsession.EventQueueState:
		c.mu.Lock()
		if busy, _ := payload["busy"].(bool); busy && c.phase != SoloPhaseIdle {
			payload["phase"] = string(c.phase)
			payload["userMsgId"] = c.turnID
			if c.execution != nil {
				payload["execution"] = c.execution
			}
		}
		sid := c.sandboxID
		c.mu.Unlock()
		if c.svc.sbx != nil && sid != 0 {
			payload["steerable"] = c.svc.sbx.SupportsSteer(sid)
		}
	case chatsession.EventTurnBegin:
		keep = chatsession.KeepBegin
	case chatsession.EventTurnDone, chatsession.EventError:
		c.mu.Lock()
		payload["userMsgId"] = c.turnID
		if c.execution != nil {
			payload["execution"] = c.execution
		}
		c.phase = SoloPhaseIdle
		c.sandboxID = 0
		c.mu.Unlock()
		keep = chatsession.KeepEnd
	}
	c.stream.Session(event, payload, keep)
}

func (c *soloChat) setPhase(phase SoloPhase) {
	c.mu.Lock()
	if phase == SoloPhaseIdle || c.phase == phase {
		c.mu.Unlock()
		return
	}
	c.phase = phase
	c.mu.Unlock()
	c.publishPhase()
}

// publishPhase sends the turn's phase, with the sandbox's steer capability
// once the turn has a sandbox.
func (c *soloChat) publishPhase() {
	c.mu.Lock()
	payload := map[string]any{"phase": string(c.phase)}
	sid := c.sandboxID
	c.mu.Unlock()
	if c.svc.sbx != nil && sid != 0 {
		payload["steerable"] = c.svc.sbx.SupportsSteer(sid)
	}
	c.stream.Session(string(SoloEventPhase), payload, chatsession.KeepAppend)
}

func (c *soloChat) onAcp(raw json.RawMessage) {
	c.mu.Lock()
	c.reply.Add(raw)
	c.events.Add(raw)
	c.mu.Unlock()
	c.stream.Acp(raw)
}

// applySoloResumeSnapshot attaches the session fields that KeepNone frames
// would otherwise lose when a slow subscriber is closed and the client resubscribes.
func applySoloResumeSnapshot(qs map[string]any, row *models.SoloSession) {
	if qs == nil || row == nil {
		return
	}
	qs["status"] = string(row.Status)
	qs["error"] = row.Error
	qs["sandboxId"] = row.SandboxID
	qs["currentModelId"] = row.CurrentModelID
	qs["currentConfigurationId"] = row.CurrentConfigurationID
	qs["initialConfigurationId"] = row.InitialConfigurationID
	qs["currentModelSet"] = row.CurrentModelSet
	qs["reasoningEffort"] = row.CurrentReasoningEffort
	qs["serviceTier"] = row.CurrentServiceTier
	qs["modelNotice"] = string(row.ModelNotice)
}

func (s *SoloService) publishStatus(id string) {
	row, err := s.Load(id)
	if err != nil {
		return
	}
	c := s.acquire(id)
	c.stream.Session(string(SoloEventStatus), map[string]any{
		"status": string(row.Status), "error": row.Error, "sandboxId": row.SandboxID,
	}, chatsession.KeepNone)
}

func (s *SoloService) CurrentArtifactTurn(runID, nodeID string) (artifact.Turn, error) {
	if nodeID != models.SoloNodeID {
		return artifact.Turn{}, errors.New("invalid Solo node")
	}
	var sb models.Sandbox
	if err := s.db.Where("run_id = ? AND purpose = ? AND status = ?", runID, models.SandboxPurposeSolo, models.SandboxStatusRunning).First(&sb).Error; err != nil {
		return artifact.Turn{}, err
	}
	var session models.SoloSession
	if err := s.db.Where("id = ? AND sandbox_id = ? AND status = ?", sb.ThreadID, sb.ID, models.SoloStatusRunning).First(&session).Error; err != nil {
		return artifact.Turn{}, err
	}
	c := s.lookup(sb.ThreadID)
	if c == nil {
		return artifact.Turn{}, errors.New("there is no active Solo turn")
	}
	v := c.sess.View()
	if !v.HasActive || v.Active == nil || v.Active.Command.ChangesContext() {
		return artifact.Turn{}, errors.New("there is no active Solo turn")
	}
	return artifact.Turn{SessionID: sb.ThreadID, TurnID: v.Active.ID, SandboxID: sb.ID, ContextID: session.ContextID}, nil
}

func (s *SoloService) ArtifactDelivered(_, _ string, turn artifact.Turn, file models.ArtifactAttachment) {
	if c := s.lookup(turn.SessionID); c != nil {
		c.stream.Session(string(SoloEventArtifact), map[string]any{"userMsgId": turn.TurnID, "file": file}, chatsession.KeepAppend)
	}
}

func (c *soloChat) publishExecution(turnID string, execution *models.ChatExecution) {
	c.stream.Session(string(SoloEventExecution), map[string]any{"userMsgId": turnID, "execution": execution}, chatsession.KeepAppend)
}

type soloLiveReply struct {
	id        string
	text      string
	events    []json.RawMessage
	execution *models.ChatExecution
}

func (s *SoloService) previewLiveReply(id string) (*soloLiveReply, bool) {
	c := s.lookup(id)
	if c == nil || c.sess.Ready() {
		return nil, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.turnID == "" || c.events.Empty() {
		return nil, true
	}
	return &soloLiveReply{id: "live:" + c.turnID, text: c.reply.Text(), events: c.events.Frames(), execution: c.execution}, true
}

func (s *SoloService) previewPending(id string) []soloTurn {
	c := s.lookup(id)
	if c == nil {
		return nil
	}
	pending := c.sess.View().Pending
	out := make([]soloTurn, 0, len(pending))
	for _, item := range pending {
		out = append(out, soloTurn{ID: item.ID, Text: item.Text,
			Images:      append([]models.PromptImage(nil), item.Images...),
			Annotations: append([]models.ReactAnnotation(nil), item.Annotations...)})
	}
	return out
}

// PreviewActiveTurnID reads the active FIFO item without querying history.
// Callers must authorize the preview before publishing this opaque identifier.
func (s *SoloService) PreviewActiveTurnID(id string) string {
	if c := s.lookup(id); c != nil {
		if active, ok := c.sess.Active(); ok {
			return active.ID
		}
	}
	return ""
}
