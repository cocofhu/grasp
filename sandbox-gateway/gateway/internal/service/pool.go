package service

import (
	"context"
	"errors"
	"time"

	"sandbox-gateway/internal/driver"
	"sandbox-gateway/internal/models"
	"sandbox-gateway/internal/store"

	"github.com/cocofhu/grasp/link"
)

// Pool describes the replicas that manage this resource pool.
type Pool struct {
	ID      string
	Servers string
	Secret  string `json:"-"`
}

func (p Pool) attach(id string, env map[string]string, labels map[string]string) error {
	if p.ID == "" {
		for _, name := range []string{link.PoolEnv, link.RuntimeServersEnv, link.RuntimeInstanceEnv, link.RuntimeKeyEnv} {
			if _, found := env[name]; found {
				return errors.New("runtime allocation requires a runner")
			}
		}
		return nil
	}
	if labels["grasp.gateway.id"] != p.ID || p.Servers == "" || len(p.Secret) < 32 {
		return errors.New("invalid runner pool assignment")
	}
	env[link.PoolEnv] = p.ID
	env[link.RuntimeInstanceEnv] = id
	env[link.RuntimeServersEnv] = p.Servers
	env[link.RuntimeKeyEnv] = link.Issue(p.Secret, p.ID, id)
	delete(env, "PREVIEW_DIRECT")
	return nil
}

func binding(env map[string]string) string {
	return link.Agent{Pool: env[link.PoolEnv], Instance: env[link.RuntimeInstanceEnv], Key: env[link.RuntimeKeyEnv]}.Binding()
}

// finalizeRuntime only records the provider's state. Grasp also requires an
// authenticated runtime connection before admitting work.
func (s *SandboxService) finalizeRuntime(ctx context.Context, id string) {
	for {
		st, err := s.drv.Status(ctx, id)
		if err == nil && st == driver.StatusRunning {
			sb, e := s.store.Get(ctx, id)
			if e != nil {
				return
			}
			sb.SetEndpoints(nil)
			sb.Status, sb.Error = models.StatusRunning, ""
			s.persist(sb, "persist workload status")
			return
		}
		if st == driver.StatusStopped || st == driver.StatusError {
			s.fail(id, "runtime workload stopped")
			return
		}
		select {
		case <-ctx.Done():
			s.fail(id, "runtime workload not ready")
			return
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// ValidateStore rejects a mode change before orphan cleanup, reconciliation
// or start can mutate another installation's workloads.
func (p Pool) ValidateStore(ctx context.Context, st *store.Store) error {
	rows, err := st.List(ctx, ListFilter{})
	if err != nil {
		return err
	}
	for _, row := range rows {
		env, err := row.Env()
		if err != nil {
			return err
		}
		if env[link.PoolEnv] != p.ID {
			return errInvalidSpec
		}
		if p.ID != "" {
			agent := link.Agent{Pool: p.ID, Instance: row.ID, Key: env[link.RuntimeKeyEnv]}
			if !agent.IssuedBy(p.Secret) {
				return errInvalidSpec
			}
		}
	}
	return nil
}
