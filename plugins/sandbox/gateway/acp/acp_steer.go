package acp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/cocofhu/grasp/link"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

// SteerStatus is the bridge's answer to a steer request (op:steer_ack).
type SteerStatus string

const (
	// SteerDelivered: the running turn took the input. A user_steer event in
	// that turn's stream records it.
	SteerDelivered SteerStatus = "delivered"
	// SteerDeclined: the agent handed the input back; the turn goes on
	// without it.
	SteerDeclined SteerStatus = "declined"
	// SteerUnsupported: the agent session cannot take input mid-turn.
	SteerUnsupported SteerStatus = "unsupported"
	// SteerNoTurn: no turn of this client is running any more.
	SteerNoTurn SteerStatus = "no_turn"
	// SteerFailed: delivery was attempted and failed.
	SteerFailed SteerStatus = "failed"
)

// steerSettleWait bounds the wait for op:steer_ack once the steered turn has
// ended. The bridge answers every steer by the end of its turn, so this only
// covers an answer lost in transit. A var so tests can shrink it.
var steerSettleWait = 15 * time.Second

// turnEnd marks the chat in flight on a client: done closes when it ends.
type turnEnd struct {
	epoch int64
	opID  string
	done  chan struct{}
}

type steerAck struct {
	Op       bridgeOp    `json:"op"`
	TurnOpID string      `json:"turnOpId"`
	SteerID  string      `json:"steerId"`
	Status   SteerStatus `json:"status"`
	Message  string      `json:"message"`
}

type steerIntentKey struct{}
type steerIntent struct{ target, item string }

// WithSteerIntent binds the bridge operation and input to the two IDs saved
// in the durable delivery intent. A new client can correlate replayed events.
func WithSteerIntent(ctx context.Context, target, item string) context.Context {
	return context.WithValue(ctx, steerIntentKey{}, steerIntent{target, item})
}

func steerPrefix(target string) string { return "s-" + target + "." }

// DeliveredSteer accepts only delivery events belonging to this operation.
func DeliveredSteer(raw json.RawMessage, target string) string {
	if target == "" || !bytes.Contains(raw, []byte(`"user_steer"`)) {
		return ""
	}
	f := decodeFrame(raw)
	if f.Op != bridgeOpEvent || f.OpID != link.TurnOperation(target) || f.ev.Type != bridgeEventUserSteer {
		return ""
	}
	var data struct{ SteerID, OpID string }
	if json.Unmarshal(f.Data, &data) != nil || data.OpID != "" && data.OpID != f.OpID {
		return ""
	}
	id, ok := strings.CutPrefix(data.SteerID, steerPrefix(target))
	if !ok || uuid.Validate(id) != nil {
		return ""
	}
	return id
}

type pendingSteer struct {
	ack         chan steerAck
	opID        string
	attachments []blob.PromptImage
}

// SupportsSteer reports whether the connected agent session takes input into
// a running turn (capabilities.steer of the bridge's connected frame).
func (c *ACPClient) SupportsSteer() bool { return c.steerable.Load() }

// Steer delivers text (and attachments) into the turn this client has in
// flight. An empty status after sending is ambiguous. Only explicit negative
// responses or a local failure before transmission allow another attempt.
//
// An agent may take the input only at the turn's next step, behind a long
// tool call, so the wait is bounded by the turn rather than a fixed timeout.
func (c *ACPClient) Steer(ctx context.Context, text string, images []blob.PromptImage) (SteerStatus, error) {
	if !c.IsConnected() {
		return SteerFailed, fmt.Errorf("%w: not connected", ErrConnClosed)
	}
	opID := c.InFlightOpID()
	if opID == "" {
		return SteerNoTurn, nil
	}
	if !c.SupportsSteer() {
		return SteerUnsupported, nil
	}
	var ended <-chan struct{}
	if end := c.turnEnd.Load(); end != nil && end.opID == opID {
		ended = end.done
	}
	images, err := c.prepareImages(ctx, images)
	if err != nil {
		return SteerFailed, err
	}
	steerID := "s-" + uuid.NewString()
	if intent, ok := ctx.Value(steerIntentKey{}).(steerIntent); ok {
		if opID != link.TurnOperation(intent.target) {
			return SteerNoTurn, nil
		}
		steerID = steerPrefix(intent.target) + intent.item
	}
	ack := make(chan steerAck, 1)
	c.steerMu.Lock()
	if c.steerWaits == nil {
		c.steerWaits = map[string]pendingSteer{}
	}
	c.steerWaits[steerID] = pendingSteer{ack: ack, opID: opID, attachments: steerImageMetadata(images)}
	c.steerMu.Unlock()
	defer func() {
		c.steerMu.Lock()
		delete(c.steerWaits, steerID)
		c.steerMu.Unlock()
	}()

	msg := map[string]any{"op": "steer", "opId": opID, "epoch": c.operationEpoch(opID), "steerId": steerID, "text": text}
	attachImages(msg, images)
	c.mu.Lock()
	done := c.done
	c.mu.Unlock()
	if err := c.send(msg); err != nil {
		return "", fmt.Errorf("%w: send steer: %v", ErrConnClosed, err)
	}
	var settle <-chan time.Time
	for {
		select {
		case a := <-ack:
			if a.Status == SteerFailed {
				return SteerFailed, errors.New(firstNonEmpty(a.Message, "steer failed"))
			}
			return a.Status, nil
		case <-ended:
			ended = nil
			timer := time.NewTimer(steerSettleWait)
			defer timer.Stop()
			settle = timer.C
		case <-settle:
			return "", fmt.Errorf("steer unanswered %s after the turn ended", steerSettleWait)
		case <-done:
			select {
			case a := <-ack:
				return a.Status, nil
			default:
				return "", fmt.Errorf("%w: connection closed", ErrConnClosed)
			}
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
}

// observeSteerAck resolves a pending Steer. Acks are broadcast to every
// client of the chat; one without a waiter here belongs to another client.
func (c *ACPClient) observeSteerAck(raw []byte) {
	var a steerAck
	if json.Unmarshal(raw, &a) != nil || a.Op != bridgeOpSteerAck || a.SteerID == "" {
		return
	}
	c.steerMu.Lock()
	pending := c.steerWaits[a.SteerID]
	ch := pending.ack
	c.steerMu.Unlock()
	if ch != nil && (a.TurnOpID == "" || a.TurnOpID == pending.opID) {
		select {
		case ch <- a:
		default:
		}
	}
}

func steerImageMetadata(images []blob.PromptImage) []blob.PromptImage {
	var attachments []blob.PromptImage
	for _, image := range images {
		if image.History || !strings.HasPrefix(strings.ToLower(image.MimeType), "image/") {
			continue
		}
		if _, err := blob.ParseRef(image.Ref); err != nil {
			continue
		}
		image.Data = ""
		attachments = append(attachments, image)
	}
	return attachments
}

func matchesSteerOperation(event map[string]json.RawMessage, op string) bool {
	raw, found := event["opId"]
	if !found {
		return true
	}
	var id string
	return json.Unmarshal(raw, &id) == nil && id == op
}

// recordSteerAttachments adds metadata from the local request to the bridge's
// delivery event. Bridge-supplied references are discarded before persistence.
func (c *ACPClient) recordSteerAttachments(raw []byte) []byte {
	if !bytes.Contains(raw, []byte(`"user_steer"`)) {
		return raw
	}
	f := decodeFrame(raw)
	if f.ev.Type != bridgeEventUserSteer {
		return raw
	}
	var event map[string]json.RawMessage
	if json.Unmarshal(f.Data, &event) != nil {
		return raw
	}
	var steerID string
	_ = json.Unmarshal(event["steerId"], &steerID)
	c.steerMu.Lock()
	pending := c.steerWaits[steerID]
	c.steerMu.Unlock()
	if pending.ack != nil && pending.opID == f.OpID && f.Op == bridgeOpEvent && matchesSteerOperation(event, f.OpID) {
		// The bridge emits this event only after the Agent took the input.
		select {
		case pending.ack <- steerAck{SteerID: steerID, Status: SteerDelivered}:
		default:
		}
	}
	const attachmentsKey = "steerAttachments"
	_, supplied := event[attachmentsKey]
	if pending.opID == "" || pending.opID != f.OpID || len(pending.attachments) == 0 {
		if !supplied {
			return raw
		}
		delete(event, attachmentsKey)
	} else {
		attachments, err := json.Marshal(pending.attachments)
		if err != nil {
			return raw
		}
		event[attachmentsKey] = attachments
	}
	data, err := json.Marshal(event)
	if err != nil {
		return raw
	}
	var envelope map[string]json.RawMessage
	if json.Unmarshal(raw, &envelope) != nil {
		return raw
	}
	envelope["data"] = data
	payload, err := json.Marshal(envelope)
	if err != nil {
		return raw
	}
	return payload
}

// observeConnected records the session capabilities a connected frame
// announces. A bridge that announces none cannot steer.
func (c *ACPClient) observeConnected(raw []byte) {
	var m struct {
		Op                bridgeOp `json:"op"`
		CompactGeneration uint64   `json:"compactGeneration"`
		Capabilities      struct {
			Compact bool `json:"compact"`
			Steer   bool `json:"steer"`
		} `json:"capabilities"`
	}
	if json.Unmarshal(raw, &m) != nil || m.Op != bridgeOpConnected && m.Op != bridgeOpTurnAccepted {
		return
	}
	c.steerable.Store(m.Capabilities.Steer)
	if !m.Capabilities.Compact {
		m.CompactGeneration = 0
	}
	c.compactGeneration.Store(m.CompactGeneration)
}

// observeBridgeFrame keeps client state that does not belong to any one
// consumer of eventCh. Called from readLoop for every frame, so it must stay
// cheap for the common event frames.
func (c *ACPClient) observeBridgeFrame(raw []byte) {
	switch {
	case bytes.Contains(raw, []byte(link.TurnAccepted)):
		c.observeConnected(raw)
	case bytes.Contains(raw, []byte(`"queue_state"`)):
		c.observeQueueState(raw)
	case bytes.Contains(raw, []byte(`"steer_ack"`)):
		c.observeSteerAck(raw)
	case bytes.Contains(raw, []byte(`"connected"`)):
		c.observeConnected(raw)
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
