package resident

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"sync"
	"time"

	"github.com/rs/zerolog/log"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
	projectscodes "github.com/cocofhu/grasp/plugins/projects/api/errcodes"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/worktree"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
	"github.com/cocofhu/grasp/plugins/sandbox/runtime"
)

// SetProjectValidator checks the live project before release and the restored
// checkout before the first command can run on the new guest.
func (s *Service) SetProjectValidator(validate func(context.Context, string, string, worktree.Validator) error) {
	s.validateWorkspace = validate
}

// ProjectSandbox allocates compute independently of agents. No conversation
// profile, token or provider is used to bootstrap the shared container.
func (s *Service) ProjectSandbox(ctx context.Context, user, projectID string, repos []reporef.SessionRepo) (*sandboxrecord.Resident, error) {
	if projectID == "" || user == "" {
		return nil, errors.New("missing project ownership")
	}
	release, err := acquireLock(ctx, &s.projectStarts, projectID)
	if err != nil {
		return nil, err
	}
	defer release()
	records := sandboxrecords.NewRecords(s.db)
	row, err := records.ProjectResident(ctx, user, projectID)
	if err != nil {
		return nil, err
	}
	if row != nil && row.StartState != sandboxstate.SandboxStartReleased {
		if row.CleanupPending || row.Status == sandboxstate.SandboxStatusDeleting || (row.Status == sandboxstate.SandboxStatusError && row.StartState != sandboxstate.SandboxStartNormal) {
			return nil, errors.New("project environment unavailable")
		}
		return row, nil
	}
	if s.mgr != nil && s.mgr.Gateway() != nil && !s.mgr.Gateway().CanCreate() {
		return nil, apperr.New(http.StatusServiceUnavailable, projectscodes.SandboxServiceUnavailable, "default Runner is offline", nil)
	}
	if row == nil {
		row = &sandboxrecord.Resident{ProjectID: projectID, ProjectOwner: user, Name: gateway.NewContainerName(), Token: mcp.NewToken(), Repos: repos, Status: sandboxstate.SandboxStatusCreating, StartState: sandboxstate.SandboxStartAllocating}
		if err := s.createSandboxRow(row); err != nil {
			if existing, getErr := records.ProjectResident(ctx, user, projectID); getErr == nil && existing != nil {
				return existing, nil
			}
			return nil, err
		}
	} else {
		previous := row.Name
		row.Name, row.Token, row.Status = gateway.NewContainerName(), mcp.NewToken(), sandboxstate.SandboxStatusCreating
		row.StartState, row.Error, row.Repos = sandboxstate.SandboxStartAllocating, "", repos
		if err := s.admitSandbox(func(txCtx context.Context) error {
			return records.RetryProjectStart(txCtx, previous, row)
		}); err != nil {
			return nil, err
		}
	}
	go s.startProject(*row)
	return row, nil
}

func (s *Service) projectSpec(row *sandboxrecord.Resident, recovering bool) (gateway.Spec, error) {
	env := maps.Clone(s.env)
	if env == nil {
		env = map[string]string{}
	}
	gateway.ApplyPasswords(env, row.Token)
	repos, catalog := runtime.CloneReposWithRepositoryAuth(row.Repos, s.repository)
	creds, err := runtime.ResolveRepoCredentials(catalog, s.gitCredential)
	if err != nil {
		return gateway.Spec{}, err
	}
	// Recovery restores even dirty working trees from a complete archive.
	delete(env, "GIT_REPOS")
	if !recovering {
		gateway.ApplyRepoEnv(env, repos)
	}
	spec := gateway.Spec{Name: row.Name, Env: env, GitCredentials: creds}
	return spec.ForProject(), nil
}

func (s *Service) startProject(row sandboxrecord.Resident) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	records := sandboxrecords.NewRecords(s.db)
	if row.StartState == sandboxstate.SandboxStartAllocating {
		go renewAllocation(ctx, records, row.ID, row.Name)
	}
	fail := func(cause error) {
		if changed, err := records.FailStart(row.ID, row.Name, truncErr(cause), true); err == nil && changed {
			s.invokeConversationRecoveredHook(row.ID)
		}
	}
	check := func(cause error) {
		probe, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		s.startup.CheckAllocation(probe, row, truncErr(cause))
	}
	spec, err := s.projectSpec(&row, false)
	if err != nil {
		fail(err)
		return
	}
	row.GitBindingsFingerprint = gitBindingsFingerprint(spec.GitCredentials)
	sb, err := s.mgr.Create(ctx, spec)
	if err != nil {
		var failed *gateway.UnreadyProject
		if errors.As(err, &failed) {
			s.rejectProjectStart(records, row, failed.ID, err)
			return
		}
		check(err)
		return
	}
	if err := s.waitProjectBridge(ctx, sb); err != nil {
		s.rejectProjectStart(records, row, sb.ID, err)
		return
	}
	services := sandboxops.ServicesFor(sb)
	saved, err := records.CompleteStart(row.ID, row.Name, sb.ID, services, row.GitBindingsFingerprint, time.Now())
	if err != nil {
		check(err)
		return
	}
	if saved {
		s.invokeConversationRecoveredHook(row.ID)
		return
	}
	s.reclaimLateAllocation(records, row.Name, sb.ID)
}

func (s *Service) rejectProjectStart(records sandboxrecords.StartLeases, row sandboxrecord.Resident, name string, cause error) {
	claimed, err := records.RejectStart(row.ID, row.Name, name, truncErr(cause))
	if err != nil {
		log.Warn().Err(err).Uint("sandbox", row.ID).Msg("record failed project launch")
		return
	}
	if !claimed {
		s.reclaimLateAllocation(records, row.Name, name)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s.startup.DiscardRejected(ctx, row.ID, name)
}

func renewAllocation(ctx context.Context, records sandboxrecords.StartLeases, id uint, reservation string) {
	ticker := time.NewTicker(sandboxops.ProjectStartLease / 3)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := records.RenewStartLease(ctx, id, reservation); err != nil && ctx.Err() == nil {
				log.Warn().Err(err).Uint("sandbox", id).Msg("renew project allocation")
			}
		}
	}
}

// A late success can race adoption, release or replacement. Reclaim only
// the exact guest we created, after verifying both inventory and ownership.
func (s *Service) reclaimLateAllocation(records sandboxrecords.StartLeases, reservation, id string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	inventory := s.mgr.ManagedInventory(ctx)
	if !inventory.Observed(id) {
		log.Warn().Err(inventory.Err()).Str("guest", id).Msg("verify late project allocation")
		return
	}
	for _, guest := range inventory.Guests {
		if guest.ID != id || guest.Labels[gateway.CorrelationNameKey()] != reservation {
			continue
		}
		claimed, err := records.StartClaimed(ctx, reservation, id)
		if err != nil {
			log.Warn().Err(err).Str("guest", id).Msg("check late project allocation owner")
			return
		}
		if !claimed {
			if err := s.mgr.DestroyByName(ctx, id); err != nil {
				log.Warn().Err(err).Str("guest", id).Msg("release unclaimed project allocation")
			}
		}
		return
	}
}

// AcquireProject serializes recovery, then pins the guest while callers
// perform Git or setup work. Other chats can enter during a long script.
func (s *Service) AcquireProject(ctx context.Context, user, projectID string, repos []reporef.SessionRepo) (worktree.Client, func(), error) {
	row, err := s.ProjectSandbox(ctx, user, projectID, repos)
	if err != nil {
		return nil, nil, err
	}
	if row.Status == sandboxstate.SandboxStatusCreating || row.Status == sandboxstate.SandboxStatusPulling {
		if err := s.WaitReady(ctx, row.ID, nil); err != nil {
			return nil, nil, err
		}
	}
	use, err := s.pinRunningProject(ctx, row.ID)
	if err != nil {
		return nil, nil, fmt.Errorf("open project environment: %w", err)
	}
	if use.row.ProjectID != projectID || use.row.ProjectOwner != user {
		use.release()
		return nil, nil, sandboxapi.ErrWorkspaceBusy
	}
	s.mu.Lock()
	if s.projectUses == nil {
		s.projectUses = make(map[uint]int)
	}
	s.projectUses[row.ID]++
	s.mu.Unlock()
	client := use.guest.WithWorktreeLease(use.lifetime, func(ctx context.Context) error {
		return sandboxrecords.NewRecords(s.db).CheckWorkspace(ctx, row.ID, use.owner)
	})
	return client, sync.OnceFunc(func() {
		defer use.release()
		s.MarkModelActivity(row.ID)
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.projectUses[row.ID]--; s.projectUses[row.ID] == 0 {
			delete(s.projectUses, row.ID)
		}
	}), nil
}

type projectReader struct {
	lifetime context.Context
	owner    string
	row      *sandboxrecord.Resident
	guest    *gateway.Sandbox
	release  func()
}

func canAttachProject(row *sandboxrecord.Resident) bool {
	return row.HasProject() && !row.CleanupPending && row.Status == sandboxstate.SandboxStatusRunning &&
		row.StartState == sandboxstate.SandboxStartNormal && row.RecoveryPhase == sandboxstate.SandboxRecoveryPhaseUnset
}

// Probe before acquiring a reader. If the provider has paused the guest,
// simultaneous probes must not hold leases that block the restore writer.
// This observation alone never authorizes attaching to a guest.
func (s *Service) probeRunningProject(ctx context.Context, id uint) (*sandboxrecord.Resident, bool, error) {
	row, err := s.Get(id)
	if err != nil || !canAttachProject(row) || row.WorkspaceLeases.Releasing(time.Now()) {
		return row, false, err
	}
	status, err := s.mgr.ProbeStatus(ctx, row.Name)
	return row, status == string(sandboxstate.SandboxObservationRunning), err
}

// Lock only for the transition to a shared lease. Another controller may
// have stopped or replaced the guest since observation or restoration.
func (s *Service) acquireProjectReader(ctx context.Context, id uint, name string) (*projectReader, error) {
	unlock, err := s.lockSandboxRecovery(ctx, id)
	if err != nil {
		return nil, err
	}
	defer unlock()
	lifetime, cancel := context.WithCancel(context.WithoutCancel(ctx))
	owner, drop, err := s.watchWorkspace(ctx, id, false, cancel)
	release := func() { cancel(); drop() }
	if err != nil {
		cancel()
		return nil, err
	}
	row, err := s.Get(id)
	if err != nil {
		release()
		return nil, err
	}
	if !canAttachProject(row) || row.Name != name || !row.WorkspaceLeases.Users[owner].After(time.Now()) {
		release()
		return nil, sandboxapi.ErrWorkspaceBusy
	}
	return &projectReader{lifetime: lifetime, row: row, owner: owner, release: release}, nil
}

// Only restoration needs the exclusive path. It probes again under the
// recovery lock, so concurrent turns reuse the first successful wake.
func (s *Service) pinRunningProject(ctx context.Context, id uint) (*projectReader, error) {
	observed, running, err := s.probeRunningProject(ctx, id)
	if err != nil {
		return nil, err
	}
	name := observed.Name
	var sb *gateway.Sandbox
	if !running {
		sb, _, err = s.ensureObserved(ctx, observed)
		if err != nil {
			return nil, err
		}
		name = sb.ID
	}
	use, err := s.acquireProjectReader(ctx, id, name)
	if err != nil {
		return nil, err
	}
	if sb == nil {
		sb, err = s.mgr.Attach(ctx, name)
		if err != nil {
			use.release()
			return nil, err
		}
		sb.Password = use.row.Token
		s.TouchActivity(id)
	}
	if err := sandboxrecords.NewRecords(s.db).CheckWorkspace(ctx, id, use.owner); err != nil {
		use.release()
		return nil, err
	}
	use.guest = sb
	return use, nil
}

// WorkspaceDir is the guest root from which all space paths are resolved.
func (s *Service) WorkspaceDir() string {
	if s.mgr != nil && s.mgr.WorkspaceDir != "" {
		return s.mgr.WorkspaceDir
	}
	return "/root/workspace"
}
