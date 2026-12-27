package service

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"sandbox-gateway/internal/driver"
	"sandbox-gateway/internal/models"
	"sandbox-gateway/internal/store"

	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/link"
)

// Pool holds the resource identity and the Runtime bootstrap settings.
type Pool struct {
	RootCA    string
	ID        string
	RunnerURL string
	Target    driver.Target
	Secret    string `json:"-"`
}

func (p Pool) attach(id string, env map[string]string, labels map[string]string) error {
	if p.ID == "" || labels["grasp.gateway.id"] != p.ID || link.ValidateGateway(p.RunnerURL) != nil || len(p.Secret) < 32 {
		return errors.New("invalid Gateway pool assignment")
	}
	delete(env, link.IdentityFileEnv)
	delete(env, link.RunnerCAEnv)
	if p.RootCA != "" {
		env[link.RunnerCAEnv] = p.RootCA
	}
	env[link.PoolEnv] = p.ID
	env[link.InstanceEnv] = id
	env[link.GatewayEnv] = p.RunnerURL
	p.rotateIdentity(id, env)
	return nil
}

func (p Pool) rotateIdentity(id string, env map[string]string) {
	env[link.GenerationEnv] = rand.Text()
	env[link.RunnerKeyEnv] = link.Issue(p.Secret, p.ID, id)
}

func binding(env map[string]string) string { return runnerIdentity(env).Binding() }
func runnerIdentity(env map[string]string) link.Agent {
	return link.Agent{Generation: env[link.GenerationEnv], Pool: env[link.PoolEnv], Instance: env[link.InstanceEnv], Key: env[link.RunnerKeyEnv]}
}

// finalizeRuntime only records the provider's state. Grasp also requires an
// authenticated runtime connection before admitting work.
func (s *SandboxService) finalizeRuntime(ctx, life context.Context, id string) {
	for {
		st, err := s.drv.Status(ctx, id)
		if err == nil && st == driver.StatusRunning {
			sb, e := s.store.Get(ctx, id)
			if e != nil {
				s.deferProbe(id)
				return
			}
			sb.Status, sb.Error = models.StatusRunning, ""
			if !s.persist(life, sb, "persist workload status") {
				// Reload under the lifecycle guard on the next pass. Never replay
				// this write against a different version or a newer operation.
				s.deferProbe(id)
			}
			return
		}
		if err == nil && (st == driver.StatusStopped || st == driver.StatusError) {
			s.fail(life, id, "runtime workload stopped")
			return
		}
		select {
		case <-ctx.Done():
			if err != nil {
				// A failed lookup is not evidence that the replacement stopped.
				s.deferProbe(id)
				return
			}
			s.fail(life, id, "runtime workload not ready")
			return
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// Both live status requests and the background poller may observe readiness.
// Commit only against the interrupted record, never a new lifecycle attempt.
func (s *SandboxService) observeRecovery(ctx context.Context, attempt *provisioningAttempt, st driver.Status, expired bool) bool {
	sb := attempt.recovery
	if !s.ownsProvisioning(sb.ID, attempt) {
		return true
	}
	next, reason := models.StatusError, ""
	switch st {
	case driver.StatusRunning:
		next = models.StatusRunning
	case driver.StatusStopped:
		next = models.StatusStopped
	case driver.StatusNotFound:
		reason = "resource not found on reconcile"
	case driver.StatusError:
		reason = "runtime workload failed"
	default:
		if !expired {
			return false
		}
		reason = "runtime workload not ready"
	}
	if err := s.store.FinishRuntimeRecovery(ctx, sb, next, reason); err != nil {
		log.Warn().Err(err).Str("sandbox_id", sb.ID).Msg("persist runtime recovery")
		if !expired {
			return false
		}
		s.deferProbe(sb.ID)
	}
	s.finishProvisioning(sb.ID, attempt)
	return true
}

func (s *SandboxService) pollRecovery(attempt *provisioningAttempt, lookupFailed bool) {
	ctx, cancel := context.WithTimeout(s.workCtx, s.cfg.FinalizeTimeout)
	defer cancel()
	id := attempt.recovery.ID
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			if lookupFailed {
				s.deferProbe(id)
				s.finishProvisioning(id, attempt)
				return
			}
			s.observeRecovery(s.workCtx, attempt, driver.StatusPending, true)
			return
		case <-ticker.C:
			if !s.ownsProvisioning(id, attempt) {
				return
			}
			st, err := s.drv.Status(ctx, id)
			lookupFailed = err != nil
			if err == nil && s.observeRecovery(s.workCtx, attempt, st, false) {
				return
			}
		}
	}
}

// ValidateStore checks saved allocations before claiming the pool or starting
// any worker that could change another installation's workloads.
func (p Pool) ValidateStore(ctx context.Context, st *store.Store) error {
	if p.ID == "" || len(p.Secret) < 32 || link.ValidateGateway(p.RunnerURL) != nil {
		return errInvalidSpec
	}
	rows, err := st.List(ctx, ListFilter{})
	if err != nil {
		return err
	}
	for _, row := range rows {
		env, err := row.Env()
		if err != nil {
			return err
		}
		if env[link.PoolEnv] != p.ID || row.Namespace != p.Target.Namespace {
			return errInvalidSpec
		}
		agent := link.Agent{Generation: env[link.GenerationEnv], Pool: p.ID, Instance: row.ID, Key: env[link.RunnerKeyEnv]}
		if !agent.IssuedBy(p.Secret) || env[link.InstanceEnv] != row.ID {
			return errInvalidSpec
		}
		if err := link.ValidateGateway(env[link.GatewayEnv]); err != nil {
			return err
		}
	}
	digest, err := p.targetDigest(ctx)
	if err != nil {
		return err
	}
	return st.ClaimPool(ctx, digest)
}

func (p Pool) targetDigest(ctx context.Context) (string, error) {
	// Only the pool and its resource target persist across Server rollouts.
	// The registration URL and trust bundle can change independently.
	identity := []string{"gateway/pool/v1", p.ID, p.Target.Kind, p.Target.Endpoint, p.Target.Namespace, p.Target.Dialect}
	if p.Target.CredentialID != "" {
		identity = append(identity, p.Target.CredentialID)
	}
	if p.Target.Kind == "e2b" {
		// The control plane and the recipient of sandbox traffic are
		// separate choices. Validate both before starting any workers.
		if p.Target.SandboxOrigin == "" {
			identity = append(identity, "provider-domain")
		} else {
			identity = append(identity, "sandbox-proxy", p.Target.SandboxOrigin)
		}
	}
	if p.Target.Kind == "kubernetes" {
		if p.Target.NamespaceIdentity == nil {
			return "", errors.New("cannot verify Kubernetes namespace identity")
		}
		uid, err := p.Target.NamespaceIdentity.NamespaceUID(ctx)
		if err != nil {
			return "", err
		}
		if uid == "" {
			return "", errors.New("empty Kubernetes namespace identity")
		}
		identity = append(identity, uid)
	}
	data, err := json.Marshal(identity)
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, []byte(p.Secret))
	mac.Write(data)
	return hex.EncodeToString(mac.Sum(nil)), nil
}

// Ready checks storage availability and the current pool identity.
func (s *SandboxService) Ready(ctx context.Context) error {
	if err := s.store.Ready(ctx); err != nil {
		return err
	}
	if s.store.C == nil {
		if err := s.store.RunnerRoutes().Ready(ctx); err != nil {
			return err
		}
	}
	return s.verifyTarget(ctx)
}

// A namespace can be recreated after startup. Never interpret an empty
// inventory in a different cluster as proof that the workload was deleted.
func (s *SandboxService) verifyTarget(ctx context.Context) error {
	target := driver.TargetOf(s.drv)
	if target.Kind != "kubernetes" {
		return nil
	}
	pool := s.cfg.Pool
	pool.Target = target
	digest, err := pool.targetDigest(ctx)
	if err != nil {
		return err
	}
	return s.store.VerifyPool(ctx, digest)
}

func (s *SandboxService) checkNamespace(sb *models.Sandbox) error {
	if sb.Namespace != driver.TargetOf(s.drv).Namespace {
		return errors.New("saved workload namespace does not match the gateway driver")
	}
	return nil
}
