package acp

import (
	"bytes"
	"context"
	"encoding/json"
	"time"
)

type turnStreamKey struct{}

type turnStream struct {
	after   int
	prefix  []json.RawMessage
	publish func(json.RawMessage, int) (json.RawMessage, bool)
}

// WithTurnStream supplies the confirmed prefix and a synchronous publication
// barrier. Only new, contiguous positions reach the event callback.
func WithTurnStream(ctx context.Context, after int, prefix []json.RawMessage, publish func(json.RawMessage, int) (json.RawMessage, bool)) context.Context {
	return context.WithValue(ctx, turnStreamKey{}, turnStream{after, prefix, publish})
}

func streamFor(ctx context.Context) turnStream {
	s, _ := ctx.Value(turnStreamKey{}).(turnStream)
	return s
}

// One reader orders both the receipt suffix and subsequent live events.
// A lost transport discards only unconfirmed positions. The next observation
// requests them again from the original worker.
type orderedTurn struct {
	turnStream
	pending map[int]json.RawMessage
	gap     <-chan time.Time
}

func (o *orderedTurn) restore(c *ACPClient, result *ChatResult) error {
	position := 0
	for _, raw := range o.prefix {
		f := decodeFrame(raw)
		if f.OpID != result.OpID || f.Op != bridgeOpEvent || f.ev.Type == bridgeEventUnset || f.TurnSeq != position+1 || result.doneSeen {
			return ErrResumePending
		}
		c.applyFrame(f, result)
		position = f.TurnSeq
	}
	if position != o.after {
		return ErrResumePending
	}
	return nil
}

func (o *orderedTurn) accept(c *ACPClient, result *ChatResult, f frame, raw json.RawMessage, onEvent func(json.RawMessage)) (bool, error) {
	if f.Op != bridgeOpEvent || f.OpID != result.OpID {
		return false, nil
	}
	if f.TurnSeq < 1 || f.ev.Type == bridgeEventUnset {
		return false, ErrResumePending
	}
	if f.TurnSeq <= o.after {
		return false, nil
	}
	if f.TurnSeq != o.after+1 {
		return false, o.deferFrame(f.TurnSeq, raw)
	}
	for {
		var ok bool
		f, raw, ok = o.commit(f, raw)
		if !ok {
			return false, ErrResumePending
		}
		o.after = f.TurnSeq
		delete(o.pending, o.after)
		if onEvent != nil {
			onEvent(raw)
		}
		if c.applyFrame(f, result) {
			return true, nil
		}
		raw = o.pending[o.after+1]
		if raw == nil {
			if len(o.pending) == 0 {
				o.gap = nil
			}
			return false, nil
		}
		f = decodeFrame(raw)
	}
}

// Use the committed projection for both the callback and the result. On
// takeover restore will read exactly this envelope from the confirmed prefix.
func (o *orderedTurn) commit(f frame, raw json.RawMessage) (frame, json.RawMessage, bool) {
	if o.publish == nil {
		return f, raw, true
	}
	data, ok := o.publish(raw, f.TurnSeq)
	if !ok || bytes.Equal(data, raw) {
		return f, data, ok
	}
	saved := decodeFrame(data)
	return saved, data, saved.Op == f.Op && saved.OpID == f.OpID && saved.TurnSeq == f.TurnSeq && saved.ev.Type != bridgeEventUnset
}

func (o *orderedTurn) deferFrame(seq int, raw json.RawMessage) error {
	// Bound reordering memory. A gap timeout detaches only the observer,
	// even if the worker is still emitting heartbeats.
	if seq-o.after > 512 {
		return ErrResumePending
	}
	if o.pending == nil {
		o.pending = make(map[int]json.RawMessage)
	}
	if o.gap == nil {
		o.gap = time.After(2 * time.Second)
	}
	if _, exists := o.pending[seq]; !exists {
		o.pending[seq] = raw
	}
	return nil
}

// Cancellation can race with the final deltas. A terminal frame beyond a
// hole is not proof that the output has reached the publication barrier.
func (o *orderedTurn) cancel(c *ACPClient, result *ChatResult, onEvent func(json.RawMessage)) bool {
	var err error
	ok := c.cancelTurnAndWait(result.OpID, cancelAckWait, func(raw json.RawMessage) {
		if err == nil {
			_, err = o.accept(c, result, decodeFrame(raw), raw, onEvent)
		}
	})
	return ok && err == nil && len(o.pending) == 0
}
