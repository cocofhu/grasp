package monitor

import (
	"context"
	"encoding/json"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/link"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

func TestMonitorStreamsAndForgetsOnlySelectedProject(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	guest := sandboxschema.Sandbox{Name: "guest", ProjectID: "app", ProjectOwner: "alice", Status: sandboxstate.SandboxStatusRunning}
	if err := db.Create(&guest).Error; err != nil {
		t.Fatal(err)
	}
	server := miniredis.RunT(t)
	endpoint := "redis://" + server.Addr()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	reader, writer := net.Pipe()
	defer func() { _ = writer.Close() }()
	defer func() { _ = reader.Close() }()
	m := New(db, "tenant", endpoint, func(_ context.Context, name string) (net.Conn, error) {
		if name != guest.Name {
			t.Errorf("wrong guest %s", name)
		}
		return reader, nil
	})
	done := make(chan struct{})
	go func() { defer close(done); m.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	deadline, _ := ctx.Deadline()
	if err := writer.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-time.Second).UnixMilli()
	sample := link.MetricSample{Version: 1, At: at, Millis: 10000, Boot: strings.Repeat("f", 32), Sequence: 1, Values: map[string]float64{"cpu": 25}}
	encode := json.NewEncoder(writer)
	// A replay has the same boot and sequence, even if its values differ.
	// The next write is acknowledged only after the previous line is handled.
	for _, value := range []float64{25, 90} {
		sample.Values["cpu"] = value
		if err := encode.Encode(sample); err != nil {
			t.Fatal(err)
		}
	}
	sample.Sequence++
	sample.At = time.Now().Add(time.Hour).UnixMilli()
	if err := encode.Encode(sample); err != nil {
		t.Fatal(err)
	}
	var b [1]byte
	if _, err := writer.Read(b[:]); err == nil || ctx.Err() != nil {
		t.Fatal("invalid timestamp did not end the stream", err, ctx.Err())
	}
	cancel()
	<-done
	ctx = t.Context()
	if server.Exists(m.prefix + "app:lease") {
		t.Fatal("collector retained its lease")
	}
	observer := New(db, "tenant", endpoint, nil)
	defer func() { _ = observer.cache.Close() }()
	window, err := observer.Read(ctx, guest.ProjectID, at-10000, at+10000)
	if err != nil || window.Summary["cpu"].Count != 1 || window.Summary["cpu"].Peak != 25 {
		t.Fatal("replayed or missing sample", err, window.Summary)
	}
	history, err := observer.history.Range(ctx, guest.ProjectID, 60000, at-60000, at+10000)
	if err != nil || len(history) != 1 || history[0].Values["cpu"].Last != 25 {
		t.Fatal("first sample was not persisted", err, history)
	}
	for _, suffix := range []string{"app:lease", "other", "other:lease"} {
		if err := server.Set(m.prefix+suffix, "other"); err != nil {
			t.Fatal(err)
		}
	}
	if err := observer.Forget(ctx, "app"); err != nil || server.Exists(m.prefix+"app") || server.Exists(m.prefix+"app:lease") || !server.Exists(m.prefix+"other") || !server.Exists(m.prefix+"other:lease") {
		t.Fatal("incorrect project cleanup", err, server.Keys())
	}
}

func TestCollectorRejectsReplacedResident(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	guest := sandboxschema.Sandbox{Name: "new", ProjectID: "app", ProjectOwner: "alice", Status: sandboxstate.SandboxStatusRunning}
	if err := db.Create(&guest).Error; err != nil {
		t.Fatal(err)
	}
	server := miniredis.RunT(t)
	reader, writer := net.Pipe()
	defer func() { _ = writer.Close() }()
	defer func() { _ = reader.Close() }()
	m := New(db, "tenant", "redis://"+server.Addr(), func(context.Context, string) (net.Conn, error) { return reader, nil })
	defer func() { _ = m.cache.Close() }()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	deadline, _ := ctx.Deadline()
	if err := writer.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		m.consume(ctx, record.Resident{ID: guest.ID, Name: "old", ProjectID: "app", ProjectOwner: "alice", Status: guest.Status})
	}()
	err := json.NewEncoder(writer).Encode(link.MetricSample{Version: 1, Boot: strings.Repeat("a", 32), Sequence: 1, At: time.Now().UnixMilli()})
	<-done
	if err != nil || ctx.Err() != nil || len(server.Keys()) != 0 {
		t.Fatal("accepted replaced resident", err, ctx.Err(), server.Keys())
	}
}
