package gateway

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"maps"
	"strings"

	"github.com/cocofhu/grasp/link"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
)

// WorkloadReleased distinguishes a current release from an old archive
// retained after the workload was successfully restored.
func (m *Manager) WorkloadReleased(ctx context.Context, id string) (bool, error) {
	sb, err := m.gw.Inspect(ctx, id)
	if err != nil {
		return false, err
	}
	return sb.WorkloadReleased, nil
}

// ResumePrepared rebuilds only application inputs for a released workload.
// The gateway keeps its original workspace, mounts, image and resource limits;
// a snapshot-backed warm resume ignores this patch entirely.
func (m *Manager) ResumePrepared(ctx context.Context, id string, spec Spec) (*Sandbox, error) {
	return m.ResumePreparedChecked(ctx, id, spec, context.Context.Err)
}

// ResumePreparedChecked revalidates the writer after loading gateway metadata
// and preparing potentially slow restore inputs.
func (m *Manager) ResumePreparedChecked(ctx context.Context, id string, spec Spec, check func(context.Context) error) (*Sandbox, error) {
	if m.gw == nil {
		return nil, fmt.Errorf("no gateway client")
	}
	if strings.TrimSpace(spec.ConfigHome) == "" && spec.Env["GRASP_PROJECT_RUNTIME"] != "1" {
		return nil, fmt.Errorf("cold resume requires a prepared agent configuration")
	}
	current, err := m.gw.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := current.validateWorkspace(); err != nil {
		return nil, err
	}
	if current.EnvKeys == nil {
		return nil, fmt.Errorf("gateway record is missing saved environment keys")
	}
	var data []byte
	var bootstrap string
	if m.runtime != nil {
		data, _, err = m.runtime.Current()
		if err != nil {
			return nil, err
		}
		bootstrap, err = runtimeBootstrapScript(data)
		if err != nil {
			return nil, err
		}
	}
	plan, err := m.inputs.publish(ctx, id, spec.ConfigHome, spec.ConfigRoot, spec.GitCredentials, data)
	if err != nil {
		return nil, err
	}
	env := maps.Clone(spec.Env)
	if env == nil {
		env = make(map[string]string)
	}
	delete(env, "SSH_KEY")
	delete(env, "WORKSPACE_DIR")
	if _, set := env["SKIP_INNER_DOCKER"]; !set {
		env["SKIP_INNER_DOCKER"] = "1"
	}
	keys := make([]string, 0, len(current.EnvKeys))
	for _, key := range current.EnvKeys {
		if key != "SSH_KEY" && key != "WORKSPACE_DIR" {
			keys = append(keys, key)
		}
	}
	if err := check(ctx); err != nil {
		m.inputs.revoke(ctx, plan.Grant)
		return nil, err
	}
	if err := m.gw.StartPrepared(ctx, id, GWStartOptions{
		BootstrapScript: bootstrap, Bootstrap: plan,
		RuntimeBinding: current.RuntimeBinding, RestoreEnv: env, ReplaceEnvKeys: keys,
	}); err != nil {
		// The gateway may already be recreating the guest. Its original
		// inputs must remain downloadable even if the reply was lost.
		return nil, fmt.Errorf("prepare cold sandbox resume: %w", err)
	}
	sb, err := m.waitResume(ctx, id, check)
	if err != nil {
		return nil, err
	}
	// Guest startup fetches the bundles asynchronously. They expire by TTL.
	sb.ConfigRoot = spec.ConfigRoot
	return sb, nil
}

// Resume restarts the existing sandbox. Unlike Create, a failed resume never
// destroys the workload: its writable layer may be the only copy of user files.
func (m *Manager) Resume(ctx context.Context, id string) (*Sandbox, error) {
	return m.ResumeChecked(ctx, id, context.Context.Err)
}

// ResumeChecked verifies the caller can still start the saved guest.
func (m *Manager) ResumeChecked(ctx context.Context, id string, check func(context.Context) error) (*Sandbox, error) {
	if m.gw == nil {
		return nil, fmt.Errorf("no gateway client")
	}
	if m.runtime != nil {
		data, _, err := m.runtime.Current()
		if err != nil {
			return nil, err
		}
		bootstrap, err := runtimeBootstrapScript(data)
		if err != nil {
			return nil, err
		}
		plan, err := m.inputs.commit(ctx, id, []link.BootFile{{Role: link.BootRuntime}}, data)
		if err != nil {
			return nil, fmt.Errorf("prepare sandbox resume inputs: %w", err)
		}
		if err := check(ctx); err != nil {
			m.inputs.revoke(ctx, plan.Grant)
			return nil, err
		}
		if err := m.gw.StartPrepared(ctx, id, GWStartOptions{
			BootstrapScript: bootstrap, Bootstrap: plan,
		}); err != nil {
			// As with create, an unacknowledged start may need the grant until expiry.
			return nil, fmt.Errorf("prepare sandbox resume: %w", err)
		}
	} else if err := check(ctx); err != nil {
		return nil, err
	} else if err := m.gw.Start(ctx, id); err != nil {
		return nil, err
	}
	return m.waitResume(ctx, id, check)
}

// WaitForRunning attaches a pending sandbox without starting it a second time.
func (m *Manager) WaitForRunning(ctx context.Context, id string) (*Sandbox, error) {
	if _, err := m.gw.WaitRunning(ctx, id, m.createTimeout); err != nil {
		return nil, fmt.Errorf("sandbox resume not ready (workspace retained): %w", err)
	}
	return m.Attach(ctx, id)
}

func runtimeBootstrapScript(data []byte) (string, error) {
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	defer func() { _ = zr.Close() }()
	tr := tar.NewReader(zr)
	for {
		h, err := tr.Next()
		if err != nil {
			return "", fmt.Errorf("runtime bootstrap script missing: %w", err)
		}
		if strings.TrimPrefix(h.Name, "./") != "scripts/grasp-bootstrap.sh" {
			continue
		}
		if h.Size > 128<<10 || h.Typeflag != tar.TypeReg {
			return "", fmt.Errorf("invalid runtime bootstrap script")
		}
		script, err := io.ReadAll(tr)
		if err != nil {
			return "", err
		}
		return string(script), nil
	}
}

// Stop saves recovery state and releases the workload for a later Resume.
// The gateway owns provider-specific persistence and restore-point identifiers.
func (m *Manager) Stop(ctx context.Context, id string, keep int) error {
	if m.gw == nil {
		return fmt.Errorf("no gateway client")
	}
	return m.gw.Stop(ctx, id, keep)
}

// RecoveryKind resolves the driver's persistence contract. An unavailable
// gateway is an error, never permission to destroy a possibly stateful guest.
func (m *Manager) RecoveryKind(ctx context.Context, id string) (sandboxstate.SandboxRecoveryKind, error) {
	if m.gw == nil {
		return sandboxstate.SandboxRecoveryKindUnset, fmt.Errorf("no gateway client")
	}
	driver, err := m.gw.Driver(ctx, id)
	if err != nil {
		return sandboxstate.SandboxRecoveryKindUnset, err
	}
	kind := recoveryKindForDriver(Driver(driver))
	if kind == sandboxstate.SandboxRecoveryKindUnset {
		return kind, fmt.Errorf("unsupported sandbox recovery driver %q", driver)
	}
	return kind, nil
}

// KnownRecoveryKind returns the recovery kind from observed gateway metadata.
func (m *Manager) KnownRecoveryKind(id string) sandboxstate.SandboxRecoveryKind {
	if m == nil || m.gw == nil {
		return sandboxstate.SandboxRecoveryKindUnset
	}
	return recoveryKindForDriver(m.gw.knownDriver(id))
}

func recoveryKindForDriver(driver Driver) sandboxstate.SandboxRecoveryKind {
	switch driver {
	case DriverE2B:
		return sandboxstate.SandboxRecoveryKindSnapshot
	case DriverDocker, DriverKubernetes:
		return sandboxstate.SandboxRecoveryKindFiles
	default:
		return sandboxstate.SandboxRecoveryKindUnset
	}
}
