// Package daemon runs the project services behind the outbound Runner link.
package daemon

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"backend/internal/desktop"
	"backend/internal/managed"
	"backend/internal/metrics"

	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/link"
)

type runtime struct {
	metrics   *metrics.Sampler
	managed   *managed.Manager
	api       http.Handler
	activity  func() (bool, string)
	terminals atomic.Int64
	control   *desktop.ControlStore
	dir       string
	editor    editor
}

// Run starts the authenticated project API on a private Unix socket. The
// instance identity must leave the environment before starting children.
func Run(api http.Handler, activity func() (bool, string)) error {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	agent := link.Agent{IdentityFile: os.Getenv(link.IdentityFileEnv), Generation: os.Getenv(link.GenerationEnv), RootCA: os.Getenv(link.RunnerCAEnv), Pool: os.Getenv(link.PoolEnv), Instance: os.Getenv(link.InstanceEnv), Key: os.Getenv(link.RunnerKeyEnv)}
	endpoint := os.Getenv(link.GatewayEnv)
	for _, key := range []string{link.IdentityFileEnv, link.GenerationEnv, link.RunnerCAEnv, link.RunnerKeyEnv, link.InstanceEnv, link.GatewayEnv, link.PoolEnv} {
		if err := os.Unsetenv(key); err != nil {
			return err
		}
	}
	if agent.Binding() == "" {
		return errors.New("invalid runtime identity")
	}
	return run(ctx, api, agent, endpoint, activity, "/run")
}

func run(ctx context.Context, api http.Handler, agent link.Agent, endpoint string, activity func() (bool, string), root string) error {
	dir, err := os.MkdirTemp(root, "grasp-")
	// An unprivileged local Runner may not own /run. Keep the socket in
	// a fresh 0700 directory, just like the private Chat Worker sockets.
	if root == "/run" && os.Geteuid() != 0 && errors.Is(err, os.ErrPermission) {
		dir, err = os.MkdirTemp("", "grasp-")
	}
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	ln, err := net.Listen("unix", filepath.Join(dir, "api.sock"))
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	session := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if turnPath(req.URL.Path) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		api.ServeHTTP(w, req)
	})
	srv := &http.Server{Handler: session, ReadHeaderTimeout: 15 * time.Second}
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln); cancel() }()
	rt := runtime{managed: managed.New(ctx, "/root/workspace"), metrics: metrics.New(ctx), api: api, dir: dir, activity: activity, editor: editor{ctx: ctx, dir: dir},
		control: desktop.NewControlStore(desktop.DefaultPaths(), nil)}
	err = agent.Run(ctx, endpoint, rt.serve, func(err error) { log.Warn().Err(err).Msg("runtime reconnecting") })
	cancel()
	_ = srv.Close()
	rt.editor.wg.Wait()
	if e := <-served; !errors.Is(e, http.ErrServerClosed) {
		return e
	}
	if errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}

func (r *runtime) serve(ctx context.Context, ln net.Listener) {
	var tasks sync.WaitGroup
	defer tasks.Wait()
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		tasks.Go(func() {
			defer func() { _ = c.Close() }()
			_ = link.ServeService(c, func(t link.OpenRequest) (func(net.Conn), func(), error) {
				log.Debug().Str("operation", t.Operation).Str("connection", t.Connection).Msg("Runner received service request")
				if t.Service == link.Turn {
					if r.api == nil || !link.IsTurnOperation(t.Operation) {
						return nil, nil, link.ErrService
					}
					return func(conn net.Conn) { r.turn(ctx, t.Operation, conn) }, nil, nil
				}
				return r.open(ctx, t.Target)
			})
		})
	}
}

func (r *runtime) open(ctx context.Context, t link.Target) (func(net.Conn), func(), error) {
	if !t.Valid() {
		return nil, nil, link.ErrService
	}
	if t.Service == link.Managed && r.managed != nil {
		return r.managed.Serve, nil, nil
	}
	if t.Service == link.Metrics && r.metrics != nil {
		return func(c net.Conn) { r.metrics.Stream(ctx, c) }, nil, nil
	}
	if t.Service == link.Activity {
		return func(c net.Conn) {
			_, _ = c.Write([]byte{r.activityStatus()})
		}, nil, nil
	}
	// Reserve a terminal before the open ACK. ServeService runs cleanup
	// even if that ACK fails. Internal SSH probes never reserve a terminal.
	if t.Service == link.Terminal {
		serve, _, err := serveSSH(ctx)
		if err != nil {
			return nil, nil, err
		}
		r.terminals.Add(1)
		return serve, func() { r.terminals.Add(-1) }, nil
	}
	if t.Service == link.SSH {
		return serveSSH(ctx)
	}
	local, err := r.dial(ctx, t)
	if err != nil {
		return nil, nil, err
	}
	return func(c net.Conn) { link.Relay(ctx, c, local) }, func() { _ = local.Close() }, nil
}

func (r *runtime) activityStatus() byte {
	state := activityStatus(r.activity())
	if state == link.ActivityIdle || state == link.ActivityBackground {
		// Viewing the desktop or keeping a WSS transport open is passive.
		if (r.managed != nil && r.managed.Active()) || r.terminals.Load() > 0 || r.control != nil && r.control.Read().Holder == desktop.HolderUser {
			return link.ActivityInteraction
		}
	}
	return state
}

func activityStatus(busy bool, reason string) byte {
	switch {
	case !busy:
		return link.ActivityIdle
	case reason == "background":
		return link.ActivityBackground
	case reason == "chat", strings.HasPrefix(reason, "turn:"), strings.HasPrefix(reason, "queue:"):
		return link.ActivityModel
	default:
		// Unreachable workers and binding changes cannot establish idleness.
		return link.ActivityUnknown
	}
}

func (r *runtime) dial(ctx context.Context, t link.Target) (net.Conn, error) {
	d := net.Dialer{Timeout: 5 * time.Second}
	switch t.Service {
	case link.Session:
		return d.DialContext(ctx, "unix", filepath.Join(r.dir, "api.sock"))
	case link.IDE:
		return r.editor.dial(ctx)
	case link.Browser:
		return d.DialContext(ctx, "tcp", "127.0.0.1:9222")
	case link.Desktop:
		return d.DialContext(ctx, "tcp", "127.0.0.1:6080")
	case link.Application:
		return d.DialContext(ctx, "tcp", "127.0.0.1:"+strconv.Itoa(int(t.Port)))
	default:
		return nil, fmt.Errorf("unsupported service %d", t.Service)
	}
}
