package acp

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/cocofhu/grasp/link"
)

func TestTurnStreamRequiresPublication(t *testing.T) {
	id := link.TurnOperation("input")
	source := func(n int, text string) json.RawMessage {
		e := tagged(chunkFrame(text), id)
		e["turnSeq"] = n
		raw, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	first := source(1, "A")
	c := NewACPClient("localhost", 0)
	r := &ChatResult{OpID: id}
	var published []int
	o := orderedTurn{turnStream: turnStream{
		prefix: []json.RawMessage{first}, after: 1,
		publish: func(raw json.RawMessage, n int) (json.RawMessage, bool) {
			published = append(published, n)
			return raw, n != 3
		},
	}}
	if err := o.restore(c, r); err != nil || r.Narration != "A" {
		t.Fatal("failed to restore confirmed position", err)
	}
	var delivered []int
	accept := func(raw json.RawMessage) error {
		_, err := o.accept(c, r, decodeFrame(raw), raw, func(v json.RawMessage) {
			delivered = append(delivered, decodeFrame(v).TurnSeq)
		})
		return err
	}
	for _, frame := range []json.RawMessage{first, source(3, "B"), source(3, "B")} {
		if err := accept(frame); err != nil {
			t.Fatal(err)
		}
	}
	if len(published) != 0 || o.after != 1 || o.gap == nil {
		t.Fatal("advanced across the gap")
	}
	if !errors.Is(accept(source(2, "B")), ErrResumePending) || o.after != 2 || r.Narration != "AB" ||
		!slices.Equal(delivered, []int{2}) || !slices.Equal(published, []int{2, 3}) {
		t.Fatalf("after=%d text=%q delivered=%v published=%v", o.after, r.Narration, delivered, published)
	}
	for _, seq := range []int{0, -1, 515} {
		if !errors.Is(accept(source(seq, "bad")), ErrResumePending) || o.after != 2 {
			t.Fatalf("accepted invalid sequence %d", seq)
		}
	}
	o.after = 2
	if !errors.Is(o.restore(c, &ChatResult{OpID: id}), ErrResumePending) {
		t.Fatal("accepted an incomplete prefix")
	}
}

func TestTurnStreamUsesCommittedFrame(t *testing.T) {
	id := link.TurnOperation("retry")
	chunk := func(text string) json.RawMessage {
		event := tagged(chunkFrame(text), id)
		event["turnSeq"] = 1
		raw, err := json.Marshal(event)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	first, retry := chunk("first"), chunk("conflict")
	o := orderedTurn{turnStream: turnStream{publish: func(json.RawMessage, int) (json.RawMessage, bool) {
		return first, true
	}}}
	c := NewACPClient("localhost", 0)
	live, restored := &ChatResult{OpID: id}, &ChatResult{OpID: id}
	var seen json.RawMessage
	_, err := o.accept(c, live, decodeFrame(retry), retry, func(raw json.RawMessage) { seen = raw })
	if err != nil || !bytes.Equal(seen, first) || live.Narration != "first" {
		t.Fatal("callback or live result used the uncommitted retry", err)
	}
	o.prefix = []json.RawMessage{first}
	if err := o.restore(c, restored); err != nil || restored.Narration != live.Narration {
		t.Fatal("restored result diverged from live result", err)
	}
}

func TestTurnStreamGapDetachesObserver(t *testing.T) {
	id := link.TurnOperation("saved")
	end := tagged(doneFrame(), id)
	end["turnSeq"] = 2
	snap := map[string]any{"op": "connected", "chatId": "chat", "sessionId": "native", "resumed": true,
		"running": map[string]string{"opId": id}, "eventLog": []any{end}}
	client := observerFixture(t, snap, nil)
	ctx := WithExecution(WithWorkerGeneration(t.Context(), "bound"), "saved", 3)
	result, err := client.ResumeTurn(ctx, "saved", func(json.RawMessage) { t.Error("delivered a terminal across a gap") })
	if result != nil || !errors.Is(err, ErrResumePending) {
		t.Fatalf("settled a missing interval: %v %v", result, err)
	}
}
