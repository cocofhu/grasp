package service

import (
	"context"
	"crypto/subtle"
	"net/http"
	"strings"
	"time"

	"sandbox-gateway/internal/models"

	"github.com/cocofhu/grasp/link"
)

// A connection alone never authorizes new work. Recheck the committed launch
// for every stream, even when an older process still holds a live connection.
func (s *SandboxService) currentRunner(ctx context.Context, id, binding string) bool {
	if id == "" || len(id) > 128 || id == "." || id == ".." || strings.ContainsAny(id, "/\\?#%") || binding == "" {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	sb, err := s.store.Get(ctx, id)
	if err != nil || sb.ID != id || sb.Status != models.StatusRunning || sb.WorkloadReleased {
		return false
	}
	spec, err := s.specForStart(sb)
	if err != nil || s.verifyTarget(ctx) != nil {
		return false
	}
	identity := runnerIdentity(spec.Env)
	if !identity.IssuedBy(s.cfg.Pool.Secret) || subtle.ConstantTimeCompare([]byte(identity.Binding()), []byte(binding)) != 1 {
		return false
	}
	if spec.Bootstrap != "" {
		// The download ticket may have expired. Only the sealed launch identity
		// matters here. Registration does not grant access to bootstrap files.
		grant, err := s.cfg.Pool.unsealBoot(spec)
		return err == nil && grant.Generation == identity.Generation
	}
	return true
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
	s.runners.Serve(w, r, a.Binding())
}

func (s *SandboxService) RunnerOnline(binding string) bool { return s.runners.Connected(binding) }

func (s *SandboxService) ServeStream(w http.ResponseWriter, r *http.Request, id string) {
	binding := r.Header.Get(link.BindingHeader)
	if !s.currentRunner(r.Context(), id, binding) {
		http.Error(w, "offline", http.StatusServiceUnavailable)
		return
	}
	s.runners.ServeStream(w, r, binding)
}

// Retire the previous launch only after the lifecycle transition is durable.
func (s *SandboxService) retireRunner(sb *models.Sandbox) {
	if env, err := sb.Env(); err == nil {
		s.runners.Disconnect(binding(env))
	}
}
