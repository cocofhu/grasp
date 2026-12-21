package resident

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime/debug"
	"strings"
	"time"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/sandboxops"

	"github.com/rs/zerolog/log"
	"gorm.io/gorm"
)

// agentContainerExtra carries the launch knobs of Solo agent containers.
type agentContainerExtra struct {
	Repos []models.SessionRepo
	// Language is the Solo session's frozen Agent language; it selects the
	// platform rules and skills the sandbox gets.
	Language lang.Tag
	// Resident selects Solo ownership callbacks; its idle policy is shared.
	Resident bool
	// OnEnv receives the env key provenance once the env is final.
	OnEnv func(sources map[string]string)
	// OnFail runs after the row is marked as error.
	OnFail func(err error)
	// OnReady runs after the row is marked as running.
	OnReady func()
	// Restore fills the workspace once SSH and ACP are ready, before the
	// chat session opens. A failure destroys the new sandbox.
	Recovering bool
	// InitialChatModel selects only the sandbox's first chat. Empty follows the primary model.
	InitialChatModel           string
	InitialChatReasoningEffort *string
	InitialChatServiceTier     *string
}

// Check after preparation, which can outlive a close. Serialize with removal
// only for this check, so a slow image pull does not block other operations.
func (s *Service) beginResidentLaunch(ctx context.Context, id uint, name string) (bool, error) {
	unlock, err := s.lockSoloRecovery(ctx, id)
	if err != nil {
		return false, err
	}
	defer unlock()
	ok, err := sandboxrecords.NewRecords(s.db).BeginLaunch(ctx, id, name)
	if !ok {
		return false, err
	}
	s.launching.Store(id, struct{}{})
	return true, nil
}

// A conditional miss can mean a peer already adopted the same guest.
// Destroy only a confirmed orphan or our own failed launch.
func (s *Service) discardUncommittedGuest(ctx context.Context, id uint, name string, sb *sandbox.Sandbox) bool {
	current, err := s.Get(id)
	missing := errors.Is(err, gorm.ErrRecordNotFound)
	ours := err == nil && current.Name == name && current.RecoveryPhase == models.SandboxRecoveryPhaseLaunching
	if (!missing && !ours) || sandboxops.CheckSoloActivity(ctx) != nil {
		return false
	}
	sb.Destroy(context.Background())
	return true
}

func (s *Service) reportStartFailure(id uint, runID, reason string, extra agentContainerExtra, err error) {
	if extra.Resident {
		s.releaseSandboxScope(models.SandboxPurposeSolo, runID, reason)
	}
	if extra.OnFail != nil {
		extra.OnFail(err)
	}
}

func (s *Service) startOwnedContainer(worker context.Context, id uint, name, profile, threadID, runID, sharedToken string, platformSpecs []sandbox.MCPServerSpec, agent agentapi.Agent, extra agentContainerExtra) {
	// Cover on-demand image pull + create (same budget as Manager createTimeout / g2.3).
	ctx, cancel := context.WithTimeout(worker, 20*time.Minute)
	defer cancel()

	records := sandboxrecords.NewRecords(s.db)
	// A terminal callback may itself request removal. Only the worker
	// that started the gateway request owns the local launch marker.
	var launched bool
	finishLaunch := func() {
		if launched {
			s.launching.Delete(id)
			launched = false
		}
	}
	defer finishLaunch()
	fail := func(err error) {
		if sandboxops.CheckSoloActivity(worker) != nil {
			return
		}
		log.Warn().Err(err).Str("name", name).Uint("id", id).Msg("agent sandbox start failed")
		failed, saveErr := records.FailStart(id, name, prompts.StoredFailureText(s.Language(id), err), time.Now())
		if saveErr == nil && !failed {
			return
		}
		finishLaunch()
		s.reportStartFailure(id, runID, "solo_sandbox_failed", extra, err)
	}
	defer func() {
		if r := recover(); r != nil {
			log.Error().Str("name", name).Uint("id", id).Interface("panic", r).
				Bytes("stack", debug.Stack()).Msg("agent sandbox start panicked")
			fail(fmt.Errorf("panic during sandbox start: %v", r))
		}
	}()

	prepared, err := s.prepareAgentContainer(profile, threadID, runID, sharedToken, name, platformSpecs, agent, extra)
	if err != nil {
		fail(err)
		return
	}
	spec, specs, backend := prepared.Spec, prepared.MCP, prepared.Backend
	home, modelFingerprint := spec.ConfigHome, prepared.ModelFingerprint
	configRoot, gitCredentials := spec.ConfigRoot, spec.GitCredentials

	if sandboxops.CheckSoloActivity(worker) != nil {
		_ = os.RemoveAll(home)
		return
	}
	ok, err := s.beginResidentLaunch(ctx, id, name)
	if !ok {
		_ = os.RemoveAll(home)
		if err != nil {
			fail(err)
		} else if extra.OnFail != nil {
			extra.OnFail(fmt.Errorf("sandbox reservation cancelled during preparation"))
		}
		return
	}
	launched = true

	var initialize func(context.Context, *sandbox.Sandbox)
	if extra.Resident {
		initialize = func(ctx context.Context, handle *sandbox.Sandbox) {
			s.initializeSoloWorkspaceChanges(ctx, handle, threadID)
		}
	}
	sb, acp, err := s.launcher.CreateResident(ctx, spec, specs, initialize)
	if err != nil {
		fail(err)
		return
	}

	if sandboxops.CheckSoloActivity(worker) != nil {
		// The current owner controls the gateway workload. Only dispose
		// of this worker's local resources.
		acp.Close()
		_ = os.RemoveAll(home)
		return
	}
	activeAt := time.Now()
	endpoint := sandboxapi.ResidentEndpoint{Host: sb.Host, ACPPort: sb.Port, CodeServerPort: sb.CodeServerPort}
	saved, err := records.CompleteStart(id, sb.Name, home, endpoint, modelFingerprint, gitBindingsFingerprint(gitCredentials), activeAt)
	if err != nil || !saved {
		acp.Close()
		_ = os.RemoveAll(home)
		if !s.discardUncommittedGuest(worker, id, name, sb) {
			return
		}
		if err != nil {
			// A failed compensating delete still needs the correlation name.
			fail(err)
			return
		}
		finishLaunch()
		s.reportStartFailure(id, runID, "solo_sandbox_removed", extra, fmt.Errorf("sandbox record removed during start"))
		return
	}
	s.mu.Lock()
	s.live[id] = &liveSandbox{
		sb: sb, acp: acp, home: home,
		prepared: prepared, soloRouteAgent: &agent,
		modelBindingFingerprint: modelFingerprint,
		gitBindingsFingerprint:  gitBindingsFingerprint(gitCredentials),
	}
	s.mu.Unlock()
	s.codex.RegisterApplied(id, sb, prepared.CodexCredentialID, backend, configRoot, prepared.CodexVersion)
	finishLaunch()
	log.Info().Str("name", sb.Name).Str("profile", profile).Str("thread", threadID).
		Uint("id", id).Bool("resident", extra.Resident).Msg("agent sandbox opened")
	if extra.OnReady != nil {
		extra.OnReady()
	}
}

func sanitizeID(s string) string {
	s = strings.ReplaceAll(s, "/", "-")
	s = strings.ReplaceAll(s, " ", "")
	if len(s) > 24 {
		s = s[:24]
	}
	return s
}
