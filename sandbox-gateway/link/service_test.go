package link

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestAllocationBinding(t *testing.T) {
	secret := rand.Text() + rand.Text()
	a := Agent{Generation: "launch", Pool: "pool", Instance: "one", Key: Issue(secret, "pool", "one")}
	if !a.IssuedBy(secret) || a.Binding() == "" {
		t.Fatal("missing credential")
	}
	b := a
	b.Instance = "two"
	if b.IssuedBy(secret) || b.Binding() == a.Binding() {
		t.Fatal("cross-instance credential")
	}
	b = a
	b.Pool = "other"
	if b.IssuedBy(secret) || a.IssuedBy(secret+"x") {
		t.Fatal("cross-pool credential")
	}
	b = a
	b.Key = Issue(secret, b.Pool, b.Instance)
	if a.Binding() == b.Binding() || !b.IssuedBy(secret) {
		t.Fatal("allocation reused")
	}
	if (Agent{}).Binding() != "" || (Agent{}).IssuedBy(secret) {
		t.Fatal("empty credential")
	}
}

func TestServiceScope(t *testing.T) {
	for _, p := range []uint16{0, 22, 5900, 6080, 6090, 6099, 8744, 8765, 9222, 9223, 17980} {
		if (Target{Service: Application, Port: p}).Valid() {
			t.Fatalf("reserved port %d", p)
		}
	}
	for _, invalid := range []Target{{}, {Service: SSH, Port: 80}, {Service: Terminal, Port: 22}, {Service: IDE, Port: 8744}, {Service: 200}} {
		if invalid.Valid() {
			t.Fatalf("bad target %#v", invalid)
		}
	}
	if !(Target{Service: Application, Port: 5173}).Valid() {
		t.Fatal("valid preview rejected")
	}
}

func TestServiceHandshake(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r := &Registry{}
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		servePeer(r, w, req, "guest", func(ctx context.Context) bool { return ctx.Err() == nil })
	}))
	defer s.Close()
	defer r.Close()
	guest := Agent{Generation: "launch", Pool: "pool", Instance: "one", Key: rand.Text() + rand.Text(), RootCA: testCA(s)}
	serve := func(_ context.Context, l net.Listener) {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			_ = ServeService(c, func(target OpenRequest) (func(net.Conn), func(), error) {
				if target.Service != IDE {
					return nil, nil, ErrService
				}
				return func(c net.Conn) { _, _ = io.WriteString(c, "ok") }, nil, nil
			})
			_ = c.Close()
		}
	}
	go func() { _ = guest.Run(ctx, "wss"+s.URL[5:]+RegistrationPath, serve, nil) }()
	until(t, func() bool { return r.Connected("guest") })
	for _, tt := range []struct {
		who    string
		target Target
		want   error
	}{
		{"guest", Target{}, ErrService}, {"other", Target{Service: IDE}, ErrOffline}, {"guest", Target{Service: SSH}, ErrService},
	} {
		if _, err := r.Request(ctx, tt.who, OpenRequest{tt.target, rand.Text(), r.Generation(ctx, "guest")}); !errors.Is(err, tt.want) {
			t.Fatal(err)
		}
	}
	c, err := r.Request(ctx, "guest", OpenRequest{Target{Service: IDE}, rand.Text(), r.Generation(ctx, "guest")})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(time.Second))
	b, err := io.ReadAll(c)
	if err != nil || string(b) != "ok" {
		t.Fatal("no acknowledgement", err)
	}
}

func TestRelayHalfClose(t *testing.T) {
	pair := func() (net.Conn, *net.TCPConn) {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		c, err := net.Dial("tcp", l.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		d, err := l.Accept()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close(); d.Close() })
		_ = c.SetDeadline(time.Now().Add(3 * time.Second))
		return d, c.(*net.TCPConn)
	}
	a, x := pair()
	b, y := pair()
	done := make(chan struct{})
	go func() { Relay(t.Context(), a, b); close(done) }()
	send := func(c, d *net.TCPConn, data string) {
		if _, err := io.WriteString(c, data); err != nil {
			t.Fatal(err)
		}
		if err := c.CloseWrite(); err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(d)
		if err != nil || string(got) != data {
			t.Fatal("lost after EOF", err)
		}
	}
	send(x, y, "request")
	send(y, x, "reply")
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("relay did not drain")
	}
}
