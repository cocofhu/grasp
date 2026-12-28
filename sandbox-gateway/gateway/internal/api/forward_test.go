package api

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"sandbox-gateway/internal/cluster"
	"sandbox-gateway/internal/config"
	"sandbox-gateway/internal/database"
	"sandbox-gateway/internal/dbtest"
	"sandbox-gateway/internal/driver"
	"sandbox-gateway/internal/driver/fake"
	"sandbox-gateway/internal/service"
	"sandbox-gateway/internal/store"

	"github.com/cocofhu/grasp/link"
)

// Record every ingress and outbound dial, including attempts which never
// arrive at a handler. The replicas share PostgreSQL, Redis and a single synthetic provider.
type replica struct {
	*httptest.Server
	svc       *service.SandboxService
	routes    *cluster.Routes
	requests  chan *http.Request
	intercept chan func(http.ResponseWriter) http.ResponseWriter
	dials     atomic.Int32
}

func newReplica(t *testing.T, pg config.DBConfig, roots *x509.CertPool, drv driver.Driver) *replica {
	t.Helper()
	db, err := database.Open(pg)
	if err != nil {
		t.Fatal(err)
	}
	sql, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sql.Close() })
	iid, err := database.InstallationID(db)
	if err != nil {
		t.Fatal(err)
	}
	st := store.New(db)
	st.C, err = cluster.Open(sql, iid, os.Getenv("TEST_REDIS_URL"), "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.C.Close)
	n := &replica{routes: st.C.Routes, requests: make(chan *http.Request, 32), intercept: make(chan func(http.ResponseWriter) http.ResponseWriter, 1)}
	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}, DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		n.dials.Add(1)
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}}
	cfg := config.Default()
	cfg.Auth.APIKeys = []string{testPoolKey}
	pool := service.Pool{ID: "local", Secret: testPoolKey, RunnerURL: "wss://pool.example/runner"}
	n.svc = service.New(drv, st, service.Config{Pool: pool, PeerTransport: transport, Resources: cfg.ResourcePolicy(), Image: "synthetic"})
	h := NewControlRouter(NewHandler(n.svc), cfg)
	n.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			select {
			case n.requests <- r.Clone(context.Background()):
			default:
				t.Error("unexpected extra requests")
			}
			select {
			case f := <-n.intercept:
				w = f(w)
			default:
			}
		}
		h.ServeHTTP(w, r)
	}))
	roots.AddCert(n.Certificate())
	t.Cleanup(n.Close)
	t.Cleanup(func() {
		if err := n.svc.Drain(context.Background()); err != nil {
			t.Error(err)
		}
	})
	return n
}

type runnerPool struct {
	a, b, c     *replica
	agent       link.Agent
	received    chan link.OpenRequest
	starts      atomic.Int32
	loseAck     atomic.Bool
	holdOpen    atomic.Bool
	writerInput chan []byte
}

func newRunnerPool(t *testing.T) *runnerPool {
	t.Helper()
	return newRunnerPoolFor(t, fake.New(), service.CreateRequest{})
}

func newRunnerPoolFor(t *testing.T, drv *fake.Driver, req service.CreateRequest) *runnerPool {
	t.Helper()
	pg, _ := dbtest.Postgres(t)
	roots := x509.NewCertPool()
	a, b, c := newReplica(t, pg, roots, drv), newReplica(t, pg, roots, drv), newReplica(t, pg, roots, drv)
	for n, name := range map[*replica]string{a: "a", b: "b", c: "c"} {
		if err := n.routes.ConfigureReplicas(name, "a="+a.URL+",b="+b.URL+",c="+c.URL); err != nil {
			t.Fatal(err)
		}
	}
	sb, err := a.svc.Create(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	waitRunning(t, a.svc, sb.ID)
	env := drv.LastCreate().Env
	agent := link.Agent{Pool: env[link.PoolEnv], Instance: sb.ID, Generation: env[link.GenerationEnv], Key: env[link.RunnerKeyEnv]}
	return &runnerPool{a: a, b: b, c: c, agent: agent, received: make(chan link.OpenRequest, 16)}
}

func (p *runnerPool) connect(t *testing.T, n *replica) func() {
	t.Helper()
	stop := p.register(t, n)
	waitRunner(t, n.svc, p.agent, true)
	return stop
}

func (p *runnerPool) register(t *testing.T, n *replica) func() {
	t.Helper()
	done := make(chan struct{})
	reg := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(done)
		n.svc.RegisterRunner(w, r)
	}))
	t.Cleanup(reg.Close)
	a := p.agent
	a.RootCA = registrationCA(reg)
	ctx, cancel := context.WithCancel(t.Context())
	go func() { _ = a.Run(ctx, "wss"+reg.URL[5:]+link.RegistrationPath, p.serve, func(error) { cancel() }) }()
	stop := func() {
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("registration did not exit")
		}
	}
	t.Cleanup(stop)
	return stop
}

// Pretend the first write succeeded, then close without sending the ACK.
type missingAck struct{ net.Conn }

func (c missingAck) Write(b []byte) (int, error) { return len(b), nil }

func (p *runnerPool) serve(_ context.Context, l net.Listener) {
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		lost := p.loseAck.Swap(false)
		if lost {
			c = missingAck{c}
		}
		_ = link.ServeService(c, func(open link.OpenRequest) (func(net.Conn), func(), error) {
			p.received <- open
			return func(conn net.Conn) {
				p.starts.Add(1)
				if open.Service == link.SSH && p.writerInput != nil {
					var buf [2]byte
					n, _ := io.ReadFull(conn, buf[:1])
					_, _ = conn.Write(buf[:n])
					m, _ := io.ReadFull(conn, buf[n:])
					p.writerInput <- buf[:n+m]
					return
				}
				if !lost {
					_, _ = conn.Write([]byte{link.ActivityIdle})
					if p.holdOpen.Swap(false) {
						_, _ = io.Copy(io.Discard, conn)
					}
				}
			}, nil, nil
		})
		_ = c.Close()
	}
}

func (p *runnerPool) call(ctx context.Context, n *replica) error {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	endpoint := n.URL + "/api/v1/sandboxes/" + p.agent.Instance + link.StreamSuffix
	c, err := link.DialService(ctx, n.Client().Transport.(*http.Transport), endpoint, testPoolKey, p.agent.Binding(), link.Target{Service: link.Activity})
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()
	_ = c.SetDeadline(time.Now().Add(3 * time.Second))
	var b [1]byte
	if _, err = io.ReadFull(c, b[:]); err != nil {
		return err
	}
	if b[0] != link.ActivityIdle {
		return errors.New("invalid activity")
	}
	return nil
}

func (p *runnerPool) online(t *testing.T, want bool) {
	t.Helper()
	for _, n := range []*replica{p.a, p.b, p.c} {
		for _, suffix := range []string{"", "/" + p.agent.Instance} {
			req := httptest.NewRequest(http.MethodGet, "/api/v1/sandboxes"+suffix, nil)
			req.Header.Set("Authorization", "Bearer "+testPoolKey)
			w := httptest.NewRecorder()
			n.Config.Handler.ServeHTTP(w, req)
			var dto sandboxDTO
			body := w.Body.Bytes()
			if suffix == "" {
				var list struct{ Sandboxes []sandboxDTO }
				if json.Unmarshal(body, &list) != nil || len(list.Sandboxes) != 1 {
					t.Fatal("list", w.Code)
				}
				dto = list.Sandboxes[0]
			} else if err := json.Unmarshal(body, &dto); err != nil {
				t.Fatal(err)
			}
			if w.Code != 200 || dto.RunnerOnline != want || dto.RuntimeBinding != p.agent.Binding() {
				t.Fatal("wrong online status", suffix, w.Code, dto.RunnerOnline)
			}
		}
	}
}

func (p *runnerPool) check(t *testing.T, entry, holder *replica, dispatched bool) string {
	t.Helper()
	if len(entry.requests) == 0 {
		t.Fatal("no entry")
	}
	r := <-entry.requests
	op := r.Header.Get(link.OperationHeader)
	if op == "" || !strings.HasSuffix(r.URL.Path, link.StreamSuffix) {
		t.Fatal("invalid ingress")
	}
	holderOp := op
	var expected string
	if entry != holder {
		if len(holder.requests) == 0 || entry.dials.Swap(0) != 1 {
			t.Fatal("missing or repeated forward")
		}
		h := <-holder.requests
		expected = h.Header.Get(link.ConnectionHeader)
		holderOp = h.Header.Get(link.OperationHeader)
		if expected == "" || h.Header.Get(link.OwnerHeader) == "" || h.Header.Get(link.PoolHeader) != p.agent.Pool || holderOp != op || !strings.HasSuffix(h.URL.Path, link.ForwardSuffix) {
			t.Fatal("forward changed request")
		}
	}
	if len(p.a.requests)+len(p.b.requests)+len(p.c.requests) != 0 || p.a.dials.Load()+p.b.dials.Load()+p.c.dials.Load() != 0 {
		t.Fatal("extra request or dial")
	}
	if !dispatched {
		if len(p.received) != 0 || p.starts.Load() != 0 {
			t.Fatal("unexpected dispatch")
		}
		t.Logf("entry=%s holder=%s expected=%s starts=0", op, holderOp, expected)
		return op
	}
	// The first 101 can be lost immediately after the Runner ACK, before
	// its handler has been scheduled.
	deadline := time.Now().Add(2 * time.Second)
	for p.starts.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if len(p.received) != 1 || p.starts.Swap(0) != 1 {
		t.Fatal("expected one receipt and one start")
	}
	got := <-p.received
	route, ok := holder.routes.Lookup(t.Context(), p.agent.Pool, p.agent.Instance, p.agent.Binding())
	if !ok || got.Operation != op || got.Connection != route.Connection || entry != holder && got.Connection != expected || got.Service != link.Activity {
		t.Fatal("Runner received a different operation or connection")
	}
	t.Logf("entry=%s holder=%s runner=%s connection=%s starts=1", op, holderOp, got.Operation, got.Connection)
	return op
}

func TestRunnerOneHop(t *testing.T) {
	p := newRunnerPool(t)
	p.online(t, false)
	stop := p.connect(t, p.a)
	p.online(t, true)
	if err := p.call(t.Context(), p.a); err != nil {
		t.Fatal(err)
	}
	first := p.check(t, p.a, p.a, true)
	if err := p.call(t.Context(), p.b); err != nil {
		t.Fatal(err)
	}
	if p.check(t, p.b, p.a, true) == first {
		t.Fatal("reused operation")
	}
	stop()
	p.online(t, false)
	p.connect(t, p.b)
	p.online(t, true)
	if err := p.call(t.Context(), p.a); err != nil {
		t.Fatal(err)
	}
	p.check(t, p.a, p.b, true)
}

func TestRunnerStaleForward(t *testing.T) {
	for _, replacement := range []string{"disconnected", "same-holder", "moved-to-entry", "moved-to-third"} {
		t.Run(replacement, func(t *testing.T) {
			p := newRunnerPool(t)
			stop := p.connect(t, p.a)
			entry := p.b
			if replacement == "moved-to-third" {
				entry = p.c
			}
			arrived, resume := make(chan struct{}), make(chan struct{})
			p.a.intercept <- func(w http.ResponseWriter) http.ResponseWriter {
				close(arrived)
				select {
				case <-resume:
				case <-time.After(6 * time.Second):
				}
				return w
			}
			done := make(chan error, 1)
			go func() { done <- p.call(t.Context(), entry) }()
			select {
			case <-arrived:
			case <-time.After(4 * time.Second):
				t.Fatal("no forward")
			}
			stop()
			next := p.a
			switch replacement {
			case "same-holder":
				p.connect(t, p.a)
			case "moved-to-entry", "moved-to-third":
				p.connect(t, p.b)
				next = p.b
			}
			close(resume)
			if err := <-done; !errors.Is(err, link.ErrRelocate) {
				t.Fatal("expected relocation", err)
			}
			stale := p.check(t, entry, p.a, false)
			if replacement != "disconnected" {
				if err := p.call(t.Context(), entry); err != nil {
					t.Fatal(err)
				}
				if p.check(t, entry, next, true) == stale {
					t.Fatal("replayed old operation")
				}
			}
		})
	}
}

type lostUpgrade struct {
	http.ResponseWriter
	beforeClose func()
}

func (w lostUpgrade) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	c, rw, err := http.NewResponseController(w.ResponseWriter).Hijack()
	if err == nil {
		if w.beforeClose != nil {
			w.beforeClose()
		}
		_ = c.Close()
	}
	return c, rw, err
}

func TestRunnerUnconfirmedForward(t *testing.T) {
	p := newRunnerPool(t)
	p.connect(t, p.a)
	for _, loss := range []string{"Runner ack", "holder upgrade", "entry upgrade"} {
		t.Run(loss, func(t *testing.T) {
			switch loss {
			case "Runner ack":
				p.loseAck.Store(true)
			case "holder upgrade":
				p.a.intercept <- func(w http.ResponseWriter) http.ResponseWriter { return lostUpgrade{ResponseWriter: w} }
			case "entry upgrade":
				p.b.intercept <- func(w http.ResponseWriter) http.ResponseWriter { return lostUpgrade{ResponseWriter: w} }
			}
			if err := p.call(t.Context(), p.b); !errors.Is(err, link.ErrOutcomeUnknown) {
				t.Fatal("ambiguous result", err)
			}
			p.check(t, p.b, p.a, true)
		})
	}
}

func TestRunnerForwardBoundary(t *testing.T) {
	p := newRunnerPool(t)
	p.connect(t, p.a)
	if err := p.call(t.Context(), p.b); err != nil {
		t.Fatal(err)
	}
	entry, forward := <-p.b.requests, <-p.a.requests
	if len(p.received) != 1 || p.starts.Swap(0) != 1 || p.b.dials.Swap(0) != 1 {
		t.Fatal("invalid control")
	}
	<-p.received
	for _, tc := range []struct {
		header, value string
		code          int
	}{
		{"Authorization", "Bearer " + p.agent.Key, 401},
		{link.PoolHeader, "another", 409},
		{link.BindingHeader, "old-launch", 409},
		{link.ConnectionHeader, "", 400},
		{link.ConnectionHeader, rand.Text(), 409},
		{link.OperationHeader, "", 400},
		{link.OperationHeader, "invalid", 400},
		{link.OwnerHeader, "https://other.invalid", 409},
		{"Grasp-Port", "22", 400},
		{"Origin", "https://untrusted.invalid", 400},
	} {
		req := forward.Clone(t.Context())
		req.Header.Set(tc.header, tc.value)
		checkRefused(t, p.a, req, tc.code)
	}
	wrongID := forward.Clone(t.Context())
	wrongID.URL.Path = "/api/v1/sandboxes/other" + link.ForwardSuffix
	checkRefused(t, p.a, wrongID, 409)
	// Even a valid forward cannot enter through the original stream route.
	back := forward.Clone(t.Context())
	back.URL.Path = entry.URL.Path
	checkRefused(t, p.b, back, 400)
	checkRefused(t, p.b, forward.Clone(t.Context()), 409)
	entry.Header.Set("Authorization", "Bearer "+p.agent.Key)
	checkRefused(t, p.b, entry, 401)
	if len(p.received) != 0 || p.starts.Load() != 0 || p.a.dials.Load()+p.b.dials.Load() != 0 {
		t.Fatal("rejected request dispatched or forwarded")
	}
}

func checkRefused(t *testing.T, n *replica, r *http.Request, want int) {
	t.Helper()
	w := httptest.NewRecorder()
	n.Config.Handler.ServeHTTP(w, r)
	if w.Code != want {
		t.Fatalf("got %d want %d", w.Code, want)
	}
	if want == 409 && w.Header().Get("Grasp-Result") != "relocate" {
		t.Fatal("missing relocation signal")
	}
}

func TestRunnerForwardDrain(t *testing.T) {
	p := newRunnerPool(t)
	p.connect(t, p.a)
	p.holdOpen.Store(true)
	endpoint := p.b.URL + "/api/v1/sandboxes/" + p.agent.Instance + link.StreamSuffix
	c, err := link.DialService(t.Context(), p.b.Client().Transport.(*http.Transport), endpoint, testPoolKey, p.agent.Binding(), link.Target{Service: link.Activity})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	_ = c.SetReadDeadline(time.Now().Add(4 * time.Second))
	var b [1]byte
	if _, err = io.ReadFull(c, b[:]); err != nil {
		t.Fatal(err)
	}
	if err := p.b.svc.Drain(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err = c.Read(b[:]); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatal("relay survived drain", err)
	}
	p.check(t, p.b, p.a, true)
	if err = p.call(t.Context(), p.b); !errors.Is(err, link.ErrOffline) || p.b.dials.Load() != 0 {
		t.Fatal("draining entry forwarded", err)
	}
	if !p.a.svc.RunnerOnline(t.Context(), p.agent.Instance, p.agent.Binding()) {
		t.Fatal("entry retired remote owner")
	}
}

// Delay a lost holder reply until the original entry itself owns the WSS.
// No retry may be hidden behind a fresh operation or a now-local route.
func TestRunnerLostUpgradeAcrossHandoff(t *testing.T) {
	p := newRunnerPool(t)
	stop := p.connect(t, p.a)
	ready, resume := make(chan struct{}), make(chan struct{})
	p.a.intercept <- func(w http.ResponseWriter) http.ResponseWriter {
		return lostUpgrade{ResponseWriter: w, beforeClose: func() {
			close(ready)
			select {
			case <-resume:
			case <-time.After(6 * time.Second):
			}
		}}
	}
	done := make(chan error, 1)
	go func() { done <- p.call(t.Context(), p.b) }()
	select {
	case <-ready:
	case <-time.After(4 * time.Second):
		t.Fatal("holder did not acknowledge")
	}
	p.check(t, p.b, p.a, true)
	stop()
	p.connect(t, p.b)
	close(resume)
	if err := <-done; !errors.Is(err, link.ErrOutcomeUnknown) {
		t.Fatal("lost upgrade", err)
	}
	if len(p.received) != 0 || p.starts.Load() != 0 || p.a.dials.Load()+p.b.dials.Load()+p.c.dials.Load() != 0 {
		t.Fatal("replayed across handoff")
	}
}

// Freeze the interval after Claim and before Install. The same condition
// also occurs when the local socket closes before the lease is released.
func TestRunnerPublicationWindow(t *testing.T) {
	p := newRunnerPool(t)
	a := p.agent
	lease, err := p.a.routes.Claim(t.Context(), a.Pool, a.Instance, a.Binding())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = lease.Release(context.Background()) }()
	if p.a.svc.RunnerOnline(t.Context(), a.Instance, a.Binding()) {
		t.Fatal("local connection not installed")
	}
	if err := p.call(t.Context(), p.a); !errors.Is(err, link.ErrOffline) {
		t.Fatal("premature local admission", err)
	}
	p.check(t, p.a, p.a, false)
	if err := p.call(t.Context(), p.b); !errors.Is(err, link.ErrRelocate) {
		t.Fatal("missing expected WSS", err)
	}
	p.check(t, p.b, p.a, false)
}
