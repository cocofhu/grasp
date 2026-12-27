package acpchunk

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
)

func TestNumberedChunksFoldOnlyInHistory(t *testing.T) {
	const run = `["op","session","agent_message_chunk"]`
	chunk := func(fields string) json.RawMessage {
		return bytes.Replace(Join(run, "x"), []byte(`"opId":"op"`), []byte(`"opId":"op",`+fields), 1)
	}
	one, two := chunk(`"turnSeq":1`), chunk(`"turnSeq":2`)
	before := bytes.Clone(one)
	if _, _, ok := (Folder{}).Split(one); ok {
		t.Fatal("replay folded a numbered frame")
	}
	var log EventLog
	log.Add(one)
	log.Add(two)
	if got := log.Frames(); len(got) != 1 || !bytes.Equal(got[0], Join(run, "xx")) || !bytes.Equal(one, before) {
		t.Fatalf("history=%s source=%s", got, one)
	}

	for _, fields := range []string{
		`"turnSeq":0`, `"turnSeq":-1`, `"turnSeq":null`, `"turnSeq":"2"`, `"turnSeq":2.5`,
		`"turnSeq":2,"extra":true`, `"turnSeq":2,"messageId":"id"`,
	} {
		middle := chunk(fields)
		var l EventLog
		l.Add(one)
		l.Add(middle)
		l.Add(two)
		if got := l.Frames(); len(got) != 3 || !bytes.Equal(got[1], middle) {
			t.Errorf("lost boundary %s: %s", fields, got)
		}
	}
}

func TestHistoryKeepsNumberedRunBoundaries(t *testing.T) {
	const (
		message = `["op","session","agent_message_chunk"]`
		thought = `["op","session","agent_thought_chunk"]`
		other   = `["op","other","agent_thought_chunk"]`
		next    = `["next","other","agent_thought_chunk"]`
	)
	var l EventLog
	var want []json.RawMessage
	for _, f := range []struct{ run, fields string }{
		{message, `"turnSeq":1,`}, {message, `"turnSeq":3,`}, {message, `"turnSeq":3,`},
		{message, ""}, {message, `"turnSeq":4,`}, {thought, `"turnSeq":5,`},
		{other, `"turnSeq":6,`}, {next, `"turnSeq":7,`},
	} {
		frame := Join(f.run, "x")
		l.Add(bytes.Replace(frame, []byte("{"), []byte("{"+f.fields), 1))
		want = append(want, frame)
	}
	if got := l.Frames(); !reflect.DeepEqual(got, want) {
		t.Fatalf("merged across run boundaries: %s", got)
	}
}
