package link

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/libp2p/go-yamux/v5"
)

func turnUpgrade(path, id string) string {
	uri := path + "?chat=chat&operation=" + id + "&epoch=1"
	if path == TurnObservePath {
		uri += "&after=4"
	}
	return strings.Replace(sessionUpgrade, "/ws", uri, 1)
}

// The database epoch, launch and Worker are unchanged. Only the Gateway
// holding the WSS has changed, including for a stream opened before upgrade.
func TestTurnHandoff(t *testing.T) {
	op := TurnOperation("head")
	start, observe := turnUpgrade(TurnStartPath, op), turnUpgrade(TurnObservePath, op)
	frame := func(command string) string {
		return sessionMessage(`{"op":"` + command + `","opId":"` + op + `","epoch":1,"text":"input","steerId":"next"}`)
	}
	prompt, cancel, steer := frame(TurnStart), frame("cancel"), frame("steer")
	for _, tc := range []struct{ name, prefix, late string }{
		{"start upgrade", "", start},
		{"observe upgrade", "", observe},
		{"first start", start, prompt},
		{"cancel after start", start + prompt, cancel},
		{"steer after start", start + prompt, steer},
		{"cancel after observe", observe, cancel},
		{"steer after observe", observe, steer},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkTurnHandoff(t, op, tc.prefix, tc.late)
			// A partial header or masked message may already be in flight.
			end := len(tc.late) - 1
			checkTurnHandoff(t, op, tc.prefix+tc.late[:end], tc.late[end:])
		})
	}
}

func checkTurnHandoff(t *testing.T, op, prefix, late string) {
	t.Helper()
	var a, b Registry
	first := OpenRequest{Target: Target{Service: Turn}, Operation: op, Connection: rand.Text()}
	owner := first.Connection
	old, peer := openMemoryService(t, &a, "launch", first, func(context.Context) bool { return owner == first.Connection })
	if prefix != "" {
		if _, err := io.WriteString(old, prefix); err != nil {
			t.Fatal(err)
		}
	}
	next := first
	next.Connection = rand.Text()
	owner = next.Connection
	fresh, observer := openMemoryService(t, &b, "launch", next, func(context.Context) bool { return owner == next.Connection })
	if n, err := io.WriteString(old, late); n != 0 || !errors.Is(err, ErrOffline) {
		t.Fatalf("old connection sent %d late bytes: %v", n, err)
	}
	checkSessionBytes(t, old, peer, prefix)
	// The observer can control the existing operation without a second start.
	resume := turnUpgrade(TurnObservePath, op) + sessionMessage(`{"op":"cancel","opId":"`+op+`","epoch":1}`)
	if _, err := io.WriteString(fresh, resume); err != nil {
		t.Fatal(err)
	}
	checkSessionBytes(t, fresh, observer, resume)
}

func turnWindowPayload(t *testing.T, op string, size int) []byte {
	t.Helper()
	upgrade := turnUpgrade(TurnStartPath, op)
	prefix := `{"op":"` + TurnStart + `","opId":"` + op + `","epoch":1,"text":"`
	const suffix = `"}`
	// The fixed window fits a masked frame with a 64-bit payload length.
	const frameHeader = 2 + 8 + 4
	padding := size - len(upgrade) - frameHeader - len(prefix) - len(suffix)
	if padding < 0 {
		t.Fatalf("cannot fit Turn message into %d bytes", size)
	}
	payload := upgrade + sessionMessage(prefix+strings.Repeat("x", padding)+suffix)
	if len(payload) != size {
		t.Fatalf("Turn message uses %d of %d bytes", len(payload), size)
	}
	return []byte(payload)
}

// Losing ownership rejects the next command. Relay must reset only that
// stream and still let an already admitted observer drain its response.
func TestTurnRelayResetsOnlyStaleStream(t *testing.T) {
	var reg Registry
	var lost atomic.Bool
	open := OpenRequest{Target: Target{Service: Turn}, Operation: TurnOperation("head"), Connection: rand.Text()}
	runner := registerMemoryRunner(t, &reg, "launch", open.Connection, func(context.Context) bool { return !lost.Load() })
	stream, worker := requestMemoryService(t, &reg, "launch", open, runner)
	other := open
	other.Operation = TurnOperation("other")
	neighbor, responder := requestMemoryService(t, &reg, "launch", other, runner)
	observe := turnUpgrade(TurnObservePath, other.Operation)
	if _, err := io.WriteString(neighbor, observe); err != nil {
		t.Fatal(err)
	}

	client, gateway := halfPipes(t)
	done := startRelay(t.Context(), gateway, stream)
	upgrade := turnUpgrade(TurnStartPath, open.Operation)
	if _, err := io.WriteString(client, upgrade); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, len(upgrade))
	if _, err := io.ReadFull(worker, buf); err != nil || string(buf) != upgrade {
		t.Fatalf("start upgrade: %q, %v", buf, err)
	}
	lost.Store(true)
	start := sessionMessage(`{"op":"` + TurnStart + `","opId":"` + open.Operation + `","epoch":1,"text":"late"}`)
	if _, err := io.WriteString(client, start); err != nil {
		t.Fatal(err)
	}
	var reset *yamux.StreamError
	if n, err := worker.Read(buf); n != 0 || !errors.As(err, &reset) || !reset.Remote {
		t.Fatalf("late start: got %d bytes and %v, want only remote reset", n, err)
	}
	waitRelay(t, "stale Turn", done)
	checkSessionBytes(t, neighbor, responder, observe)
}
