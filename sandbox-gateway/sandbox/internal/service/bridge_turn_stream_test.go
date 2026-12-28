package service

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/cocofhu/grasp/link"
)

func TestTurnLogSuffix(t *testing.T) {
	a, b := link.TurnOperation("a"), link.TurnOperation("b")
	var log eventLog
	const original = `{"op":"event","data":{"type":"session_update"}}`
	// Spare capacity catches an append that reuses the caller's buffer.
	buf := append([]byte(original), bytes.Repeat([]byte{0xa5}, 64)...)
	before := bytes.Clone(buf)
	event := json.RawMessage(buf[:len(original)])
	one := log.append(event, a)
	foreign := log.append(event, b)
	two := log.append(event, a)
	if !bytes.Equal(buf, before) {
		t.Fatal("numbering changed the source buffer")
	}
	clear(buf)
	history := log.snapshot()
	if len(history) != 3 {
		t.Fatalf("snapshot length %d", len(history))
	}
	for i, raw := range []json.RawMessage{one, foreign, two} {
		if &history[i][0] != &raw[0] || !bytes.HasPrefix(raw, before[:len(original)-1]) {
			t.Fatalf("live and replay frames diverged at %d: %s", i, raw)
		}
		var f struct{ TurnSeq int }
		if json.Unmarshal(raw, &f) != nil || f.TurnSeq != []int{1, 1, 2}[i] {
			t.Fatalf("source frame %d: %s", i, raw)
		}
	}
	suffix, ok := log.suffix(a, 1)
	if !ok || len(suffix) != 1 || !bytes.Equal(suffix[0], two) || &suffix[0][0] != &two[0] {
		t.Fatalf("wrong operation suffix %s", suffix)
	}
	if _, ok := log.suffix(b, 2); ok {
		t.Fatal("cursor beyond the end")
	}
	if _, ok := log.suffix(a, -1); ok {
		t.Fatal("invalid cursor")
	}
	log.clear()
	if _, ok := log.suffix(a, 1); ok {
		t.Fatal("old cursor accepted after reset")
	}
}
