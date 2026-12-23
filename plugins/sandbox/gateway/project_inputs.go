package gateway

import (
	"fmt"
	"strings"

	"github.com/cocofhu/grasp/internal/config"
	hostingapi "github.com/cocofhu/grasp/plugins/code-hosting/api"
)

// inputPublisher owns short-lived bootstrap bundles for both create and recovery.
type inputPublisher struct {
	store     *BundleStore
	advertise string
}

// revoke revokes unpublished inputs or inputs for a discarded guest.
func (p *inputPublisher) revoke(ids []string) {
	if p == nil || p.store == nil {
		return
	}
	for _, id := range ids {
		if strings.TrimSpace(id) == "" {
			continue
		}
		p.store.Delete(id)
	}
}

// injectPlan is the pre-start inject for one sandbox: SANDBOX_INJECT parts
// (SSH staging first, then ConfigHome), the runtime bundle URL and the shared
// Authorization header.
type injectPlan struct {
	parts      []string
	runtimeURL string
	headers    string
	ids        []string
}

func (p injectPlan) ok() bool { return len(p.parts) > 0 || p.runtimeURL != "" }

// publish publishes the complete input set under one bearer token.
func (p *inputPublisher) publish(configHome, configRoot string, gitCredentials []hostingapi.GitCredential, runtime []byte) (plan injectPlan, err error) {
	if p.store == nil {
		return plan, fmt.Errorf("sandbox inject store is unavailable")
	}
	base := strings.TrimRight(config.ResolveMCPAdvertise(p.advertise), "/")
	if base == "" {
		return plan, fmt.Errorf("sandbox inject server URL is unavailable")
	}
	token := randomHex(24)
	if token == "" {
		return plan, fmt.Errorf("sandbox inject token generation failed")
	}
	defer func() {
		if err != nil {
			p.revoke(plan.ids)
			plan = injectPlan{}
		}
	}()
	put := func(data []byte) string {
		id := p.store.PutWithToken(data, DefaultInjectBundleTTL, token)
		if id == "" {
			return ""
		}
		plan.ids = append(plan.ids, id)
		return base + "/sandbox-inject/" + id + ".tgz"
	}
	if sshData, err := packGitInjectBundle(gitCredentials); err != nil {
		return plan, fmt.Errorf("pack git inject bundle: %w", err)
	} else if sshData != nil {
		u := put(sshData)
		if u == "" {
			return plan, fmt.Errorf("publish git inject bundle failed")
		}
		plan.parts = append(plan.parts, u+"|"+SSHInjectStagingDir)
	}
	if strings.TrimSpace(configHome) != "" {
		data, err := PackConfigHomeTarGz(configHome)
		if err != nil {
			return plan, fmt.Errorf("pack config-home inject bundle: %w", err)
		} else if data != nil {
			dest := configRoot
			if dest == "" {
				dest = "/root/.cursor"
			}
			u := put(data)
			if u == "" {
				return plan, fmt.Errorf("publish config-home inject bundle failed")
			}
			plan.parts = append(plan.parts, u+"|"+dest)
		}
	}
	if runtime != nil {
		if plan.runtimeURL = put(runtime); plan.runtimeURL == "" {
			return plan, fmt.Errorf("publish runtime inject bundle failed")
		}
	}
	if !plan.ok() {
		return plan, fmt.Errorf("sandbox inject bundle is empty")
	}
	plan.headers = "Authorization: Bearer " + token
	return plan, nil
}
