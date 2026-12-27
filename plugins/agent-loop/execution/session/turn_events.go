package session

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/rs/zerolog/log"
	"gorm.io/gorm"

	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/storage/database"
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
		if review, err := c.svc.runtime.PendingStore().ActionReview(context.Background(), c.id); err == nil && review != nil {
			payload["actionReview"] = review
		}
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
	c.acpMu.Lock()
	defer c.acpMu.Unlock()
	c.mu.Lock()
	c.reply.Add(raw)
	c.events.Add(raw)
	// The guest replays from the start of the same operation on reconnect.
	// Rebuild the reply but only append new positions to the shared stream.
	c.acpPosition++
	publish := c.acpPosition > c.acpPublished
	if publish {
		c.acpPending = append(c.acpPending, append(json.RawMessage(nil), raw...))
	}
	target := c.turnID
	c.mu.Unlock()
	// A replay can be the first successful acknowledgement of a steer.
	if item := gateway.DeliveredSteer(raw, target); item != "" {
		if err := c.svc.runtime.PendingStore().ConfirmSteer(c.id, item); err != nil {
			log.Warn().Err(err).Str("session", c.id).Msg("conversation: record steer delivery")
		}
	}
	c.flushAcp()
}

// Retry a missing position before sending any later chunks. Observation
// restarts from zero, so only the contiguous committed prefix survives it.
func (c *conversationChat) flushAcp() {
	for {
		c.mu.Lock()
		if len(c.acpPending) == 0 {
			c.mu.Unlock()
			return
		}
		raw, position := c.acpPending[0], c.acpPublished+1
		c.mu.Unlock()
		if !c.stream.PublishAcp(raw, position) {
			return
		}
		c.mu.Lock()
		c.acpPublished = position
		c.acpPending[0] = nil
		c.acpPending = c.acpPending[1:]
		c.mu.Unlock()
	}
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

func (s *Service) CurrentConversationTurn(ctx context.Context, sessionID string) (attachments.Turn, error) {
	session, err := s.LoadContext(ctx, sessionID)
	if err != nil {
		return attachments.Turn{}, err
	}
	if session.Status != sessionstate.Running {
		return attachments.Turn{}, errors.New("inactive session")
	}
	running, err := s.sessionSandboxRunning(session)
	if err != nil {
		return attachments.Turn{}, err
	}
	if !running {
		return attachments.Turn{}, errors.New("inactive sandbox")
	}
	store := s.runtime.PendingStore()
	rows, err := store.ReadQueue(ctx, sessionID, true)
	if err != nil {
		return attachments.Turn{}, err
	}
	var active conversationTurn
	if len(rows) == 0 || !rows[0].Started || json.Unmarshal(rows[0].Payload, &active) != nil || active.ID != rows[0].ID || active.Command.ChangesContext() || active.PendingResult != nil {
		return attachments.Turn{}, errors.New("there is no active Conversation turn")
	}
	if err := turnqueue.CheckPlatformCall(ctx, sessionID, active.ID); err != nil {
		return attachments.Turn{}, err
	}
	if _, err := store.ActiveEpoch(ctx, sessionID, active.ID, active.Claim); err != nil {
		return attachments.Turn{}, err
	}
	return attachments.Turn{SessionID: session.ID, TurnID: active.ID, Claim: active.Claim, SandboxID: session.SandboxID, ContextID: session.ContextID}, nil
}

// StoreInteraction binds MCP calls routed to any controller to the current
// activation. The terminal transcript write consumes the same locked reply.
func (s *Service) StoreInteraction(ctx context.Context, sessionID string, questions []messageapi.ReactQuestion, forms []messageapi.ReactForm) error {
	replies := s.fileDeliveryReplies
	if replies == nil {
		return errors.New("conversation reply writer unavailable")
	}
	turn, err := s.CurrentConversationTurn(ctx, sessionID)
	if err != nil {
		return err
	}
	target := attachments.DeliveryTarget{SessionID: turn.SessionID, TurnID: turn.TurnID, ContextID: turn.ContextID, Claim: turn.Claim, SandboxID: turn.SandboxID}
	return database.NewHandle(s.db).For(ctx).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		ctx := database.WithTx(tx.Statement.Context, tx)
		if err := replies.LockReply(ctx, target); err != nil {
			return err
		}
		owned, err := turnqueue.OwnsTurn(tx, sessionID, turn.TurnID, turn.Claim)
		if err != nil {
			return err
		}
		if !owned {
			return turnqueue.ErrQueueReplaced
		}
		if err := turnqueue.CheckPlatformCall(ctx, sessionID, turn.TurnID); err != nil {
			return err
		}
		return replies.StoreInteraction(ctx, target, questions, forms)
	})
}

// NotifySession wakes observers after an external transaction appends a frame.
func (s *Service) NotifySession(sessionID string) {
	s.runtime.PendingStore().Notify(sessionID)
	if c := s.lookup(sessionID); c != nil {
		if err := c.stream.CatchUpQueue(context.Background(), c.sess.Snapshot); err != nil {
			log.Warn().Err(err).Msg("conversation: frame will be replayed on next poll")
		}
	}
}

func (c *conversationChat) publishExecution(turnID string, execution *messageapi.ChatExecution) {
	c.stream.Session(string(ConversationEventExecution), map[string]any{"userMsgId": turnID, "execution": execution}, turnqueue.KeepAppend)
}
