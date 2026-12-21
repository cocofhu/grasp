package session

import (
	"encoding/json"
	"errors"

	"github.com/rs/zerolog/log"

	artifactapi "github.com/cocofhu/grasp/internal/artifact/api"
	conversationapi "github.com/cocofhu/grasp/internal/conversation/api"
	"github.com/cocofhu/grasp/internal/gateway"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/turnqueue"
)

func (c *conversationChat) publish(event string, payload map[string]any) {
	keep := turnqueue.KeepNone
	switch event {
	case turnqueue.EventQueueState:
		c.mu.Lock()
		if busy, _ := payload["busy"].(bool); busy && c.phase != ConversationPhaseIdle {
			payload["phase"] = string(c.phase)
			payload["userMsgId"] = c.turnID
			if c.execution != nil {
				payload["execution"] = c.execution
			}
		}
		sid := c.sandboxID
		c.mu.Unlock()
		if c.svc.sbx != nil && sid != 0 {
			payload["steerable"] = c.svc.steerable(c.id)
		}
	case turnqueue.EventTurnBegin:
		keep = turnqueue.KeepBegin
	case turnqueue.EventTurnDone, turnqueue.EventError:
		c.mu.Lock()
		payload["userMsgId"] = c.turnID
		if c.execution != nil {
			payload["execution"] = c.execution
		}
		c.phase = ConversationPhaseIdle
		c.sandboxID = 0
		c.mu.Unlock()
		keep = turnqueue.KeepEnd
	}
	c.stream.Session(event, payload, keep)
}

func (c *conversationChat) setPhase(phase ConversationPhase) {
	c.mu.Lock()
	if phase == ConversationPhaseIdle || c.phase == phase {
		c.mu.Unlock()
		return
	}
	c.phase = phase
	c.mu.Unlock()
	c.publishPhase()
}

// publishPhase sends the turn's phase, with the sandbox's steer capability
// once the turn has a sandbox.
func (c *conversationChat) publishPhase() {
	c.mu.Lock()
	payload := map[string]any{"phase": string(c.phase)}
	sid := c.sandboxID
	c.mu.Unlock()
	if c.svc.sbx != nil && sid != 0 {
		payload["steerable"] = c.svc.steerable(c.id)
	}
	c.stream.Session(string(ConversationEventPhase), payload, turnqueue.KeepAppend)
}

func (c *conversationChat) onAcp(raw json.RawMessage) {
	c.mu.Lock()
	c.reply.Add(raw)
	c.events.Add(raw)
	target := c.turnID
	c.mu.Unlock()
	if item := gateway.DeliveredSteer(raw, target); item != "" {
		if err := c.svc.runtime.PendingStore().ConfirmSteer(c.id, item); err != nil {
			log.Warn().Err(err).Str("session", c.id).Msg("conversation: record steer delivery")
		}
	}
	c.stream.Acp(raw)
}

// applyConversationResumeSnapshot attaches the session fields that KeepNone frames
// would otherwise lose when a slow subscriber is closed and the client resubscribes.
func applyConversationResumeSnapshot(qs map[string]any, row *conversationapi.Session) {
	if qs == nil || row == nil {
		return
	}
	qs["status"] = string(row.Status)
	qs["error"] = row.Error
	qs["sandboxId"] = row.SandboxID
	qs["currentModelId"] = row.CurrentModelID
	qs["currentConfigurationId"] = row.CurrentConfigurationID
	qs["initialConfigurationId"] = row.InitialConfigurationID
	qs["reasoningEffort"] = row.CurrentReasoningEffort
	qs["serviceTier"] = row.CurrentServiceTier
	qs["modelNotice"] = string(row.ModelNotice)
}

func (s *Service) publishStatus(id string) {
	row, err := s.Load(id)
	if err != nil {
		return
	}
	c := s.runtime.Acquire(id)
	c.stream.Session(string(ConversationEventStatus), map[string]any{
		"status": string(row.Status), "error": row.Error, "sandboxId": row.SandboxID,
	}, turnqueue.KeepNone)
}

func (s *Service) CurrentArtifactTurn(sessionID string) (artifactapi.Turn, error) {
	session, err := s.Load(sessionID)
	if err != nil {
		return artifactapi.Turn{}, err
	}
	if session.Status != models.ConversationStatusRunning {
		return artifactapi.Turn{}, errors.New("inactive session")
	}
	running, err := s.sessionSandboxRunning(session)
	if err != nil {
		return artifactapi.Turn{}, err
	}
	if !running {
		return artifactapi.Turn{}, errors.New("inactive sandbox")
	}
	c := s.lookup(sessionID)
	if c == nil {
		return artifactapi.Turn{}, errors.New("there is no active Conversation turn")
	}
	v := c.sess.View()
	if !v.HasActive || v.Active == nil || v.Active.Command.ChangesContext() {
		return artifactapi.Turn{}, errors.New("there is no active Conversation turn")
	}
	return artifactapi.Turn{SessionID: session.ID, TurnID: v.Active.ID, SandboxID: session.SandboxID, ContextID: session.ContextID}, nil
}

func (s *Service) ArtifactDelivered(turn artifactapi.Turn, file models.ArtifactAttachment) {
	if c := s.lookup(turn.SessionID); c != nil {
		c.stream.Session(string(ConversationEventArtifact), map[string]any{"userMsgId": turn.TurnID, "file": file}, turnqueue.KeepAppend)
	}
}

func (c *conversationChat) publishExecution(turnID string, execution *models.ChatExecution) {
	c.stream.Session(string(ConversationEventExecution), map[string]any{"userMsgId": turnID, "execution": execution}, turnqueue.KeepAppend)
}

type conversationLiveReply struct {
	id        string
	text      string
	events    []json.RawMessage
	execution *models.ChatExecution
}

func (s *Service) previewLiveReply(id string) (*conversationLiveReply, bool) {
	c := s.lookup(id)
	if c == nil || c.sess.Ready() {
		return nil, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.turnID == "" || c.events.Empty() {
		return nil, true
	}
	return &conversationLiveReply{id: "live:" + c.turnID, text: c.reply.Text(), events: c.events.Frames(), execution: c.execution}, true
}

func (s *Service) previewPending(id string) []conversationTurn {
	c := s.lookup(id)
	if c == nil {
		return nil
	}
	pending := c.sess.View().Pending
	out := make([]conversationTurn, 0, len(pending))
	for _, item := range pending {
		out = append(out, conversationTurn{ID: item.ID, Text: item.Text,
			Images:      append([]models.PromptImage(nil), item.Images...),
			Annotations: append([]models.ReactAnnotation(nil), item.Annotations...)})
	}
	return out
}

// PreviewActiveTurnID reads the active FIFO item without querying history.
// Callers must authorize the preview before publishing this opaque identifier.
func (s *Service) PreviewActiveTurnID(id string) string {
	if c := s.lookup(id); c != nil {
		if active, ok := c.sess.Active(); ok {
			return active.ID
		}
	}
	return ""
}
