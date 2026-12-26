package gateway

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/rs/zerolog/log"

	hostingapi "github.com/cocofhu/grasp/plugins/code-hosting/api"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
	"github.com/cocofhu/grasp/plugins/sandbox/settings"
)

// inputPublisher owns short-lived bootstrap bundles for both create and recovery.
type inputPublisher struct {
	store     sandboxrecords.Bundles
	advertise settings.Endpoint
}

func (p *inputPublisher) revoke(ctx context.Context, grant string) {
	if grant == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err := p.store.Revoke(ctx, grant); err != nil {
		log.Warn().Err(err).Msg("sandbox input revocation failed, waiting for expiry")
	}
}

// SweepBundles retires expired grants and objects, including interrupted uploads.
func (m *Manager) SweepBundles(ctx context.Context) {
	if m == nil || m.inputs.store == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := m.inputs.store.Sweep(ctx); err != nil {
		log.Warn().Err(err).Msg("sandbox bundle cleanup failed")
	}
}

type injectPlan struct {
	parts      []string
	runtimeURL string
	headers    string
	grant      string
}

// publish prepares every input before committing a single launch grant.
func (p *inputPublisher) publish(ctx context.Context, name, configHome, configRoot string, gitCredentials []hostingapi.GitCredential, runtime []byte) (injectPlan, error) {
	var plan injectPlan
	if p.store == nil {
		return plan, fmt.Errorf("sandbox inject store is unavailable")
	}
	base := p.advertise.URL()
	if base == "" {
		return plan, fmt.Errorf("sandbox inject server URL is unavailable")
	}
	git, err := packGitInjectBundle(gitCredentials)
	if err != nil {
		return plan, fmt.Errorf("pack git inject bundle: %w", err)
	}
	inputs := [][]byte{git}
	destinations := []string{SSHInjectStagingDir}
	if strings.TrimSpace(configHome) != "" {
		data, err := PackConfigHomeTarGz(configHome)
		if err != nil {
			return plan, fmt.Errorf("pack config-home inject bundle: %w", err)
		}
		if configRoot == "" {
			configRoot = "/root/.cursor"
		}
		inputs = append(inputs, data)
		destinations = append(destinations, configRoot)
	}
	if runtime != nil {
		inputs = append(inputs, runtime)
	}
	set, err := p.store.Publish(ctx, name, DefaultInjectBundleTTL, inputs...)
	if err != nil {
		return plan, fmt.Errorf("publish sandbox inputs: %w", err)
	}
	url := func(i int) string { return base + "/sandbox-inject/" + set.Refs[i] + ".tgz" }
	for i, dest := range destinations {
		plan.parts = append(plan.parts, url(i)+"|"+dest)
	}
	if runtime != nil {
		plan.runtimeURL = url(len(destinations))
	}
	plan.headers = "Authorization: Bearer " + set.Token
	plan.grant = set.Grant
	return plan, nil
}
