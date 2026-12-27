package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cocofhu/grasp/link"
)

type delayedObservation struct {
	client            *GatewayClient
	pool              *testGateway
	guest             atomic.Pointer[link.Agent]
	held              atomic.Bool
	captured, release chan struct{}
}

func newDelayedObservation(t *testing.T) *delayedObservation {
	t.Helper()
	g, control := testPool(t, "local")
	d := &delayedObservation{client: g, captured: make(chan struct{}), release: make(chan struct{})}
	control.Config.Handler = http.HandlerFunc(d.respond)
	d.pool = startTestGateway(t, control, g.apiKey, d.guest.Load)
	t.Cleanup(func() {
		select {
		case <-d.release:
		default:
			close(d.release)
		}
	})
	return d
}

func (d *delayedObservation) respond(w http.ResponseWriter, r *http.Request) {
	a := d.guest.Load()
	online := d.pool.Connected(a.Binding())
	row := GWSandbox{ID: a.Instance, Labels: map[string]string{gatewayBindingLabel: a.Pool}, Status: "running", RunnerOnline: online, RuntimeBinding: a.Binding()}
	if !online {
		row.Status = "stopped"
	}
	if d.held.Swap(false) {
		close(d.captured)
		select {
		case <-d.release:
		case <-r.Context().Done():
			return
		}
	}
	if r.URL.Path == inventoryPath {
		_ = json.NewEncoder(w).Encode(map[string][]GWSandbox{"sandboxes": {row}})
		return
	}
	_ = json.NewEncoder(w).Encode(row)
}

func serveLoopback(_ context.Context, l net.Listener) {
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		go func() {
			defer func() { _ = c.Close() }()
			_ = link.ServeService(c, func(t link.OpenRequest) (func(net.Conn), func(), error) {
				if t.Service != link.SSH && t.Target != (link.Target{Service: link.Application, Port: 8080}) {
					return nil, nil, link.ErrService
				}
				return func(c net.Conn) { _, _ = io.Copy(c, c) }, nil, nil
			})
		}()
	}
}

func (d *delayedObservation) connect(t *testing.T, a link.Agent) func() {
	t.Helper()
	d.guest.Store(&a)
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	go func() { _ = a.Run(ctx, d.pool.endpoint, serveLoopback, nil) }()
	wait := func(want bool) {
		until := time.Now().Add(5 * time.Second)
		for d.pool.Connected(a.Binding()) != want {
			if time.Now().After(until) {
				t.Fatal("Runner connection did not settle")
			}
			time.Sleep(time.Millisecond)
		}
	}
	wait(true)
	return func() { cancel(); wait(false) }
}

func (d *delayedObservation) endpoints(t *testing.T, id string) (*GWSandbox, func(context.Context) (net.Conn, error)) {
	t.Helper()
	guest, err := d.client.Get(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	app, err := (&Manager{gw: d.client}).ApplicationDialer(t.Context(), guest.ID, 8080)
	if err != nil {
		t.Fatal(err)
	}
	return guest, app
}

func (d *delayedObservation) delay(t *testing.T, read func() error) func() {
	t.Helper()
	d.held.Store(true)
	done := make(chan error, 1)
	go func() { done <- read() }()
	select {
	case <-d.captured:
	case <-time.After(3 * time.Second):
		t.Fatal("missing captured observation")
	}
	return func() {
		close(d.release)
		if err := <-done; err != nil {
			t.Errorf("late observation: %v", err)
		}
	}
}

func openTestApplication(t *testing.T, dial func(context.Context) (net.Conn, error)) net.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	c, err := dial(ctx)
	if err != nil {
		t.Fatalf("dial application: %v", err)
	}
	return c
}

func checkEcho(t *testing.T, c net.Conn) func(string) {
	t.Helper()
	addr := c.RemoteAddr()
	t.Cleanup(func() { _ = c.Close() })
	return func(msg string) {
		t.Helper()
		_ = c.SetDeadline(time.Now().Add(3 * time.Second))
		if _, err := io.WriteString(c, msg); err != nil {
			t.Errorf("send %s: %v", addr, err)
			return
		}
		b := make([]byte, len(msg))
		if _, err := io.ReadFull(c, b); err != nil || string(b) != msg {
			t.Errorf("echo %s: %q %v", addr, b, err)
		}
	}
}

func (d *delayedObservation) checkStaleSnapshot(t *testing.T, first *GWSandbox, native string) {
	t.Helper()
	if c, err := d.client.openRuntime(t.Context(), first.ID, first.RuntimeBinding, link.Target{Service: link.SSH}); err == nil {
		_ = c.Close()
		t.Error("opened SSH on a superseded launch")
	}
	if _, err := d.client.Resolve(first, native); err == nil {
		t.Error("resolved a superseded launch")
	}
	if c, err := d.client.openRuntime(t.Context(), first.ID, first.RuntimeBinding, link.Target{Service: link.Application, Port: 8080}); err == nil {
		_ = c.Close()
		t.Error("opened an application on a superseded launch")
	}
}

func TestLateObservationCannotRetireCurrentStreams(t *testing.T) {
	for _, mode := range []string{"old-get", "stopped-list", "saved-snapshot"} {
		t.Run(mode, func(t *testing.T) {
			checkLateObservation(t, mode)
		})
	}
}

func checkLateObservation(t *testing.T, mode string) {
	t.Helper()
	d := newDelayedObservation(t)
	a := link.Agent{RootCA: d.pool.ca, Generation: "first", Pool: d.client.id, Instance: "guest", Key: link.Issue(d.client.apiKey, d.client.id, "guest")}
	id := qualifiedGatewayID(a.Pool, a.Instance)
	disconnect := d.connect(t, a)
	first, firstApp := d.endpoints(t, id)
	checkEcho(t, openTestSSH(t, d.client, first))("before pause")
	old := openTestApplication(t, firstApp)
	checkEcho(t, old)("app before pause")
	var release func()
	if mode == "old-get" {
		release = d.delay(t, func() error { _, err := d.client.Get(t.Context(), id); return err })
	}
	disconnect()
	_ = old.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, err := old.Read(make([]byte, 1)); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("application stream did not close on Runner disconnect: %v", err)
	}
	if mode == "stopped-list" {
		release = d.delay(t, func() error { _, err := d.client.List(t.Context()); return err })
	} else {
		a.Generation = "second"
	}
	d.connect(t, a)
	active, app := d.endpoints(t, id)
	ssh := openTestSSH(t, d.client, active)
	if mode == "stopped-list" && (active.Endpoint("session") != first.Endpoint("session") || active.RuntimeBinding != first.RuntimeBinding) {
		t.Fatal("same launch lost its listeners")
	}
	echo := checkEcho(t, ssh)
	echo("current ssh")
	checkEcho(t, openTestApplication(t, app))("current app")
	if mode == "saved-snapshot" {
		d.checkStaleSnapshot(t, first, a.Instance)
	} else {
		release()
	}
	echo("same ssh after delayed result")
	checkEcho(t, openTestSSH(t, d.client, active))("new ssh")
	checkEcho(t, openTestApplication(t, app))("new app")
	if !d.pool.Connected(a.Binding()) {
		t.Fatal("current Runner missing")
	}
	if mode != "stopped-list" {
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if c, err := firstApp(ctx); err == nil {
			_ = c.Close()
			t.Fatal("old application dialer survived rotation")
		}
	} else {
		checkEcho(t, openTestApplication(t, firstApp))("same launch reconnected")
	}
}
