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
	event := json.RawMessage(`{"op":"event","data":{"type":"session_update"}}`)
	one := log.append(event, a)
	foreign := log.append(event, b)
	two := log.append(event, a)
	for i, raw := range []json.RawMessage{one, foreign, two} {
		var f struct{ TurnSeq int }
		if json.Unmarshal(raw, &f) != nil || f.TurnSeq != []int{1, 1, 2}[i] {
			t.Fatalf("source frame %d: %s", i, raw)
		}
	}
	suffix, ok := log.suffix(a, 1)
	if !ok || len(suffix) != 1 || !bytes.Equal(suffix[0], two) {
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
