package service

import (
	"context"
	"crypto/subtle"
	"net/http"
	"strings"
	"time"

	"sandbox-gateway/internal/cluster"
	"sandbox-gateway/internal/driver"
	"sandbox-gateway/internal/logging"
	"sandbox-gateway/internal/models"

	"github.com/cocofhu/grasp/link"
)

type runnerUse uint8

const (
	runnerStream runnerUse = iota
	runnerRegistration
	runnerObservation
)

// A connection alone never authorizes new work. Recheck the committed launch
// for every stream, even when an older process still holds a live connection.
func (s *SandboxService) currentRunner(ctx context.Context, id, token string) bool {
	return s.verifiedRunner(ctx, id, token, runnerRegistration) != ""
}

// Registration always requires the boot credential. During recovery the
// control plane has a separate, short-lived binding for the restore writer.
// Both resolve to the same transport, never to another instance of the ID.
func (s *SandboxService) verifiedRunner(ctx context.Context, id, token string, use runnerUse) string {
	if !validRunnerRequest(id, token) {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	sb, err := s.store.Get(ctx, id)
	if err != nil || sb.ID != id {
		return ""
	}
	spec, launch := s.savedRunner(sb, token, use)
	if launch == "" || !s.liveRunner(ctx, sb, spec, s.store.Get, s.drv.VerifyRunner) {
		return ""
	}
	return launch
}

func validRunnerRequest(id, token string) bool {
	return id != "" && len(id) <= 128 && id != "." && id != ".." && !strings.ContainsAny(id, "/\\?#%") && token != ""
}

type runnerLookup func(context.Context, string) (*models.Sandbox, error)

func (s *SandboxService) liveRunner(ctx context.Context, sb *models.Sandbox, spec driver.Spec,
	get runnerLookup, verify func(context.Context, driver.Spec) bool,
) bool {
	if s.verifyTarget(ctx) != nil || !verify(ctx, spec) {
		return false
	}
	// A provider read can finish after a concurrent stop or replacement.
	current, err := get(ctx, sb.ID)
	return err == nil && current.ID == sb.ID && current.UpdatedAt.Equal(sb.UpdatedAt)
}

func (s *SandboxService) savedRunner(sb *models.Sandbox, token string, use runnerUse) (driver.Spec, string) {
	if sb.Status != models.StatusRunning || sb.WorkloadReleased {
		return driver.Spec{}, ""
	}
	spec, err := s.specForStart(sb)
	if err != nil {
		return driver.Spec{}, ""
	}
	identity := runnerIdentity(spec.Env)
	launch := identity.Binding()
	expected := launch
	if use != runnerRegistration && spec.RestoreRevision != "" {
		expected = spec.RestoreRevision
		// Only an internal observation can compare a revision directly.
		// A stream must prove possession of the original writer.
		if use == runnerStream {
			token = workspaceRevision(token)
		}
	}
	if !identity.IssuedBy(s.cfg.Pool.Secret) || subtle.ConstantTimeCompare([]byte(expected), []byte(token)) != 1 {
		return driver.Spec{}, ""
	}
	if spec.Bootstrap != "" {
		// Reconnects outlive the download ticket, never its sealed launch.
		grant, err := s.cfg.Pool.unsealBoot(spec)
		if err != nil || grant.Generation != identity.Generation {
			return driver.Spec{}, ""
		}
	}
	return spec, launch
}

// RunnerOnline reports an advisory snapshot. Every open resolves the
// route again. A remote lease can outlive a crashed holder until its TTL.
func (s *SandboxService) RunnerOnline(ctx context.Context, id, token string) bool {
	if !validRunnerRequest(id, token) {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	sb, err := s.store.Get(ctx, id)
	return err == nil && sb.ID == id && s.runnerOnline(ctx, sb, token)
}

// InventoryObserver uses the rows from one List. A positive observation still
// requires the same row version and a current route after the provider read.
func (s *SandboxService) InventoryObserver(ctx context.Context) func(*models.Sandbox, string) bool {
	if d, ok := s.drv.(driver.RunnerInventory); ok {
		ctx = d.WithRunnerInventory(ctx)
	}
	return func(sb *models.Sandbox, token string) bool {
		return validRunnerRequest(sb.ID, token) && s.runnerOnline(ctx, sb, token)
	}
}

func (s *SandboxService) runnerOnline(ctx context.Context, sb *models.Sandbox, token string) bool {
	spec, binding := s.savedRunner(sb, token, runnerObservation)
	if binding == "" || s.workCtx.Err() != nil {
		return false
	}
	// A private writer authorizes recovery, but routes always name the launch.
	routes := s.store.RunnerRoutes()
	if _, ok := routes.Lookup(ctx, s.cfg.Pool.ID, sb.ID, binding); !ok {
		return false
	}
	if !s.liveRunner(ctx, sb, spec, s.store.Get, s.drv.VerifyRunner) {
		return false
	}
	route, ok := routes.Lookup(ctx, s.cfg.Pool.ID, sb.ID, binding)
	ctx = context.WithValue(ctx, runnerOpenToken{}, runnerAccess{token, runnerObservation})
	return s.workCtx.Err() == nil && ok && (route.Origin != "" || s.runners.Generation(ctx, binding) == route.Connection)
}

// RegisterRunner is the sole handler on the Runner listener.
func (s *SandboxService) RegisterRunner(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != link.RegistrationPath || r.URL.RawPath != "" || r.Method != http.MethodGet {
		http.NotFound(w, r)
		return
	}
	key, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	a := link.Agent{Pool: r.Header.Get(link.PoolHeader), Instance: r.Header.Get(link.InstanceHeader), Generation: r.Header.Get(link.GenerationHeader), Key: key}
	if !ok || len(key) > 512 || r.Header.Get("Origin") != "" || r.URL.RawQuery != "" || r.URL.ForceQuery || a.Pool != s.cfg.Pool.ID || !a.IssuedBy(s.cfg.Pool.Secret) || !s.currentRunner(r.Context(), a.Instance, a.Binding()) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	// Hijacked connections are outside http.Server.Shutdown. Drain must wait
	// for their final conditional releases before closing the Redis client.
	s.workerMu.Lock()
	if s.draining {
		s.workerMu.Unlock()
		http.Error(w, "draining", http.StatusServiceUnavailable)
		return
	}
	s.workers.Add(1)
	s.workerMu.Unlock()
	defer s.workers.Done()
	conn := link.Accept(w, r)
	if conn == nil {
		return
	}
	defer conn.Close()
	binding := a.Binding()
	lease := s.installRunner(r.Context(), a.Instance, binding, conn)
	if lease == nil {
		return
	}
	defer releaseRunner(r.Context(), lease)
	defer s.runners.Remove(binding, conn)
	lease.Maintain(r.Context(), conn.Done())
}

// Serialize publication with stop, restart and other registrations. A launch
// verified before the WebSocket upgrade may already have been replaced.
func (s *SandboxService) installRunner(ctx context.Context, id, binding string, conn *link.Connection) *cluster.RunnerLease {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	guard, err := s.acquire(ctx, id, true)
	if err != nil {
		return nil
	}
	defer guard.Release()
	if !s.currentRunner(guard.Context, id, binding) {
		return nil
	}
	select {
	case <-conn.Done():
		return nil
	default:
	}
	lease, err := s.store.RunnerRoutes().Claim(guard.Context, s.cfg.Pool.ID, id, binding)
	if err != nil {
		logging.WarnErr(err, "Runner route registration failed", nil)
		return nil
	}
	current := s.runnerAdmission(id, binding, s.store.Get, lease.Current)
	if !s.runners.Install(binding, conn, lease.Connection(), current) {
		releaseRunner(ctx, lease)
		return nil
	}
	return lease
}

// Only a verified open or availability check carries a token. An established
// Session checks each command independently, with no restore privileges.
type runnerOpenToken struct{}

type runnerAccess struct {
	token string
	use   runnerUse
}

// A remote stop can retire this launch while its route still names this
// connection. Check the saved instance even when the lease has not moved.
func (s *SandboxService) runnerAdmission(id, launch string, get runnerLookup, current func(context.Context) bool) func(context.Context) bool {
	verify := s.drv.VerifyRunner
	if d, ok := s.drv.(driver.RunnerCommandVerifier); ok {
		verify = d.VerifyRunnerCommand
	}
	return func(ctx context.Context) bool {
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		sb, err := get(ctx, id)
		if err != nil || sb.ID != id {
			return false
		}
		access, opening := ctx.Value(runnerOpenToken{}).(runnerAccess)
		if !opening {
			access = runnerAccess{launch, runnerStream}
		}
		spec, saved := s.savedRunner(sb, access.token, access.use)
		if saved == "" || saved != launch {
			return false
		}
		// Opens already verified the allocation. A later command needs a
		// fresh probe. Check ownership last in case of a concurrent reconnect.
		return (opening || s.liveRunner(ctx, sb, spec, get, verify)) && current(ctx)
	}
}

func releaseRunner(ctx context.Context, lease *cluster.RunnerLease) {
	if _, err := lease.Release(context.WithoutCancel(ctx)); err != nil {
		logging.WarnErr(err, "Runner route release failed, awaiting expiry", nil)
	}
}

// Retire the previous launch only after the lifecycle transition is durable.
func (s *SandboxService) retireRunner(sb *models.Sandbox) {
	if env, err := sb.Env(); err == nil {
		s.runners.Disconnect(binding(env))
	}
}
