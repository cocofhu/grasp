package sandboxops

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/cocofhu/grasp/internal/clicatalog"
	"github.com/cocofhu/grasp/internal/envauth"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/runtime"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/rs/zerolog/log"
)

// CreateResident creates a sandbox and opens its initial ACP connection.
func CreateResident(ctx context.Context, mgr *sandbox.Manager, spec sandbox.Spec, specs []sandbox.MCPServerSpec, initializeWorkspace func(context.Context, *sandbox.Sandbox)) (*sandbox.Sandbox, *sandbox.ACPClient, error) {
	sb, err := mgr.Create(ctx, spec)
	if err != nil {
		_ = os.RemoveAll(spec.ConfigHome)
		return nil, nil, fmt.Errorf("create sandbox: %w", err)
	}
	if err := sandbox.WaitForACPReady(ctx, sb.Host, sb.Port, sb.Password, 120*time.Second); err != nil {
		if CheckSoloActivity(ctx) == nil {
			sb.Destroy(context.Background())
		}
		_ = os.RemoveAll(spec.ConfigHome)
		return nil, nil, fmt.Errorf("acp not ready: %w", err)
	}
	if err := CheckSoloActivity(ctx); err != nil {
		_ = os.RemoveAll(spec.ConfigHome)
		return nil, nil, err
	}
	if initializeWorkspace != nil {
		initializeWorkspace(ctx, sb)
	}
	acp := sb.ACP(spec.Language).WithSession(sb.WorkspaceDir, runtime.MCPServersJSON(specs))
	if err := acp.Connect(ctx); err != nil {
		acp.Close()
		if CheckSoloActivity(ctx) == nil {
			sb.Destroy(context.Background())
		}
		_ = os.RemoveAll(spec.ConfigHome)
		return nil, nil, fmt.Errorf("acp connect: %w", err)
	}
	return sb, acp, nil
}

// ReconnectRequest uses the resident's frozen identity and currently applied Agent.
type ReconnectRequest struct {
	Workflow             bool
	ID                   uint
	Name, Password       string
	Agent                LaunchAgent
	NotRunning           func() error
	PlatformMCP          func() []sandbox.MCPServerSpec
	Language             func() lang.Tag
	CredentialReferences func() map[string]string
	WorkDir              func() string
	SharedWorkDir        func() string
	// Settings recomputes the launch settings.json overlay (Launcher.ConfigHomeSettings).
	Settings func() (map[string]any, error)
}

// ReconnectResident restores configuration and connects to the existing workload.
func ReconnectResident(ctx context.Context, mgr *sandbox.Manager, in ReconnectRequest) (*sandbox.Sandbox, *sandbox.ACPClient, error) {
	if mgr.Status(ctx, in.Name) != string(models.SandboxObservationRunning) {
		return nil, nil, in.NotRunning()
	}
	sb, err := mgr.Attach(ctx, in.Name)
	if err != nil {
		return nil, nil, fmt.Errorf("attach: %w", err)
	}
	// The gateway record retains the workspace; the persisted token belongs to ACP.
	sb.Password = in.Password
	if in.Agent.ConfigRoot != "" {
		sb.ConfigRoot = in.Agent.ConfigRoot
	}
	specs := in.ResolvedMCP()
	language := in.Language()

	if mgr != nil {
		if home, err := in.BuildConfigHome(specs); err != nil {
			if runtime.NormalizeBackend(string(in.Agent.Backend)) == clicatalog.BackendDeepSeekHarness {
				return nil, nil, fmt.Errorf("reconnect: rebuild DeepSeek Harness config home: %w", err)
			}
			log.Warn().Err(err).Uint("sandbox", in.ID).Msg("reconnect: rebuild config home failed")
		} else {
			mgr.EnsureConfigHome(ctx, sb, home, sb.ConfigRoot)
			_ = os.RemoveAll(home)
		}
		// Re-seed the proxy and upload helpers present in the current server build.
		mgr.EnsureHelpers(ctx, sb)
	}
	acp := sb.ACP(language).
		WithSession(sb.WorkspaceDir, runtime.MCPServersJSON(specs)).
		WithBridgeModel(in.Agent.Env[envauth.EnvACPBridgeModel])
	if err := acp.Connect(ctx); err != nil {
		acp.Close()
		return nil, nil, fmt.Errorf("reconnect acp: %w", err)
	}
	return sb, acp, nil
}

// ResolvedMCP returns the MCP servers a fresh launch of the same Agent exposes.
func (in ReconnectRequest) ResolvedMCP() []sandbox.MCPServerSpec {
	return residentMCP(in.Agent.MCP, in.Agent.Env, in.CredentialReferences, in.PlatformMCP())
}

// BuildConfigHome rebuilds the config home a fresh launch of the same Agent
// writes. The caller removes the returned directory. An error leaves the live
// config home untouched.
func (in ReconnectRequest) BuildConfigHome(specs []sandbox.MCPServerSpec) (string, error) {
	var settings map[string]any
	if in.Settings != nil {
		var err error
		if settings, err = in.Settings(); err != nil {
			return "", fmt.Errorf("resolve settings.json overlay: %w", err)
		}
	}
	return buildResidentConfigHome(residentConfigHome{
		Backend: in.Agent.Backend, WorkDir: in.WorkDir(), SharedWorkDir: in.SharedWorkDir(),
		Language: in.Language(), MCP: specs, Settings: settings, Workflow: in.Workflow,
	})
}

func HasGraspToolSpec(specs []sandbox.MCPServerSpec) bool {
	for _, sp := range specs {
		if sp.Name == sandbox.GraspToolMCP {
			return true
		}
	}
	return false
}
