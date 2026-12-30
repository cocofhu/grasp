package service

import (
	"bytes"
	"encoding/json"
	"errors"
	"log"
	"strings"
	"time"

	"backend/internal/i18n"
	"backend/internal/provider"
)

// Steer ack statuses carried by op:steer_ack.
const (
	// SteerDelivered: the running turn took the input; a user_steer event in
	// that turn's stream records it.
	SteerDelivered = "delivered"
	// SteerUnsupported: this agent cannot take input mid-turn. The caller
	// interrupts the turn and runs the input as the next one.
	SteerUnsupported = "unsupported"
	// SteerDeclined: the agent handed the input back (the turn ended or went
	// on without it). The turn keeps running; the caller runs the input after
	// it.
	SteerDeclined = "declined"
	// SteerNoTurn: the named turn is not running (finished, or never started).
	SteerNoTurn = "no_turn"
	// SteerFailed: delivery was attempted and failed; message says why.
	SteerFailed = "failed"
)

// SteerTurn delivers text (and attachments) into the running turn opID and
// broadcasts op:steer_ack. The returned status is that ack's status.
func (b *Bridge) SteerTurn(op Operation, steerID, text string, images []PromptImage) string {
	op.OpID = strings.TrimSpace(op.OpID)
	opID := op.OpID
	status, message := b.steer(op, steerID, strings.TrimSpace(text), images)
	ack := map[string]any{"op": "steer_ack", "steerId": steerID, "turnOpId": opID, "status": status}
	if message != "" {
		ack["message"] = message
	}
	log.Printf("ws→acp %s oid=%s: steer %s status=%s", b.AgentLogPrefix(), opID, steerID, status)
	b.Broadcast(ack)
	return status
}

func (b *Bridge) steer(op Operation, steerID, text string, images []PromptImage) (status, message string) {
	// An agent may wait for a long tool call before accepting the input.
	// Keep the original arrival time on the event shared by live and replay.
	createdAt := time.Now().UTC()
	if !b.controls(op) {
		return SteerNoTurn, ""
	}
	opID := op.OpID
	if text == "" && len(images) == 0 {
		return SteerFailed, "empty message"
	}
	b.mu.Lock()
	sess := b.sess
	b.mu.Unlock()
	if !sessionUsable(sess) {
		return SteerNoTurn, ""
	}
	steerer, ok := sess.(provider.Steerer)
	if !ok || !sess.Capabilities().Steer {
		return SteerUnsupported, ""
	}
	if opID == "" || !b.turnRunning(opID) {
		return SteerNoTurn, ""
	}
	prompt := text
	if len(images) > 0 {
		files, err := provider.MaterializeAttachments(images)
		if err != nil {
			return SteerFailed, i18n.T(i18n.AttachmentSaveFail, err.Error())
		}
		prompt = provider.AppendAttachmentRefs(prompt, files)
	}
	// steerMu keeps the next turn from starting until this write returns, so
	// the input reaches opID's turn or none.
	b.steerMu.Lock()
	defer b.steerMu.Unlock()
	b.turnMu.Lock()
	th := b.activeTurn
	b.turnMu.Unlock()
	if th == nil || th.opID != opID || !b.controls(op) {
		return SteerNoTurn, ""
	}
	if th.compact {
		return SteerDeclined, ""
	}
	b.holdPromptDone()
	defer b.releasePromptDone()
	err := steerer.Steer(prompt)
	if err == nil {
		th.lastActivity.Store(time.Now().UnixNano())
	}
	if errors.Is(err, provider.ErrNoActiveTurn) {
		return SteerNoTurn, ""
	}
	if errors.Is(err, provider.ErrSteerDeclined) {
		return SteerDeclined, ""
	}
	if err != nil {
		return SteerFailed, err.Error()
	}
	data := map[string]any{
		"type": "user_steer", "sessionId": sess.SessionID(), "opId": opID,
		"steerId": steerID, "text": text, "createdAt": createdAt,
	}
	addAttachmentPreview(data, images)
	b.Broadcast(eventEnvelope(data, opID))
	return SteerDelivered, ""
}

// emitAgentEvent broadcasts one event of the agent session.
func (b *Bridge) emitAgentEvent(ev json.RawMessage) {
	env := eventEnvelope(b.markSessionReset(ev), b.touchActiveTurn(ev))
	if bytes.Contains(ev, []byte(`"prompt_done"`)) {
		b.holdMu.Lock()
		if b.holding {
			b.heldDone = append(b.heldDone, env)
			b.holdMu.Unlock()
			return
		}
		b.holdMu.Unlock()
	}
	b.Broadcast(env)
}

func (b *Bridge) holdPromptDone() {
	b.holdMu.Lock()
	b.holding = true
	b.holdMu.Unlock()
}

func (b *Bridge) releasePromptDone() {
	b.holdMu.Lock()
	held := b.heldDone
	b.holding, b.heldDone = false, nil
	b.holdMu.Unlock()
	for _, env := range held {
		b.Broadcast(env)
	}
}

func (b *Bridge) turnRunning(opID string) bool {
	b.turnMu.Lock()
	defer b.turnMu.Unlock()
	return b.activeTurn != nil && b.activeTurn.opID == opID
}
