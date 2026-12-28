package gateway

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/link"
	hostingapi "github.com/cocofhu/grasp/plugins/code-hosting/api"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

// inputPublisher owns short-lived bootstrap bundles for both create and recovery.
type inputPublisher struct {
	store sandboxrecords.Bundles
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

// publish prepares every input before committing a single launch grant.
func (p *inputPublisher) publish(ctx context.Context, name, configHome, configRoot string, gitCredentials []hostingapi.GitCredential, runtime []byte) (*link.Bootstrap, error) {
	git, err := packGitInjectBundle(gitCredentials)
	if err != nil {
		return nil, fmt.Errorf("pack git inject bundle: %w", err)
	}
	inputs := [][]byte{git}
	files := []link.BootFile{{Role: link.BootGit}}
	if strings.TrimSpace(configHome) != "" {
		data, err := PackConfigHomeTarGz(configHome)
		if err != nil {
			return nil, fmt.Errorf("pack config-home inject bundle: %w", err)
		}
		if configRoot == "" {
			configRoot = "/root/.cursor"
		}
		inputs = append(inputs, data)
		files = append(files, link.BootFile{Role: link.BootConfig, Destination: configRoot})
	}
	if runtime != nil {
		inputs = append(inputs, runtime)
		files = append(files, link.BootFile{Role: link.BootRuntime})
	}
	return p.commit(ctx, name, files, inputs...)
}

func (p *inputPublisher) commit(ctx context.Context, name string, files []link.BootFile, inputs ...[]byte) (*link.Bootstrap, error) {
	if p.store == nil {
		return nil, fmt.Errorf("sandbox input store is unavailable")
	}
	set, err := p.store.Publish(ctx, name, DefaultInjectBundleTTL, inputs...)
	if err != nil {
		return nil, fmt.Errorf("publish sandbox inputs: %w", err)
	}
	for i, ref := range set.Refs {
		files[i].Digest = strings.TrimPrefix(ref, set.Grant+".")
		files[i].Size = int64(len(inputs[i]))
	}
	return &link.Bootstrap{Grant: set.Grant, Token: set.Token, Until: set.Until, Files: files}, nil
}
