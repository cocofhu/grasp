package docker

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"time"

	"sandbox-gateway/internal/driver"

	"github.com/cocofhu/grasp/link"
)

// VerifyRunner pins the inspected container by ID. A renamed predecessor
// with the same allocation label must be gone before another writer can run.
// A retained start overrides the generation in the bootstrap script, while
// the allocation key and workspace in Config.Env are immutable.
func (d *Driver) VerifyRunner(ctx context.Context, spec driver.Spec) bool {
	var live struct {
		ID         string
		State      struct{ Status string }
		HostConfig struct{ NanoCpus, Memory int64 }
		Config     struct {
			Image  string
			Labels map[string]string
			Env    []string
		}
	}
	out, err := d.run(ctx, 5*time.Second, "inspect", "--type", "container", "--format", "{{json .}}", d.containerName(spec.ID))
	if err != nil || json.Unmarshal([]byte(out), &live) != nil || live.State.Status != "running" || live.ID == "" ||
		live.Config.Labels["sandbox-gateway.io/id"] != spec.ID || live.Config.Labels["grasp.gateway.id"] != spec.Env[link.PoolEnv] {
		return false
	}
	if live.Config.Image != spec.Image || live.HostConfig.Memory != spec.Resources.MemoryMB<<20 ||
		live.HostConfig.NanoCpus != int64(math.Round(spec.Resources.CPUCores*100))*10_000_000 {
		return false
	}
	env := make(map[string]string)
	for _, pair := range live.Config.Env {
		name, value, _ := strings.Cut(pair, "=")
		env[name] = value
	}
	if env[link.RunnerKeyEnv] == "" || env[link.RunnerKeyEnv] != spec.Env[link.RunnerKeyEnv] ||
		env[link.InstanceEnv] != spec.ID || env[link.PoolEnv] != spec.Env[link.PoolEnv] || env["WORKSPACE_DIR"] != spec.WorkspaceDir {
		return false
	}
	ids, err := d.run(ctx, 5*time.Second, "ps", "-q", "--no-trunc", "--filter", "label=sandbox-gateway.io/id="+spec.ID)
	return err == nil && strings.TrimSpace(ids) == live.ID
}
