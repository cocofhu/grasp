package resident

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"sync"
	"time"

	"github.com/cocofhu/grasp/internal/gateway"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/repositories/api/reporef"
	"github.com/cocofhu/grasp/internal/runtime"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/api/record"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox/api/storage"
	"github.com/cocofhu/grasp/internal/worktree"
)

// SetProjectValidator wires the Git owner into cold restore before the first
// command can run on the new guest.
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
	if row != nil && row.StartState != models.SandboxStartReleased {
		if row.CleanupPending || row.Status == models.SandboxStatusDeleting || (row.Status == models.SandboxStatusError && row.StartState == models.SandboxStartChecking) {
			return nil, errors.New("project environment unavailable")
		}
		return row, nil
	}
	if row == nil {
		row = &sandboxrecord.Resident{ProjectID: &projectID, ProjectOwner: user, Name: gateway.NewContainerName(), Token: mcp.NewToken(), Repos: repos, Status: models.SandboxStatusCreating}
		if err := s.createSandboxRow(row); err != nil {
			if existing, getErr := records.ProjectResident(ctx, user, projectID); getErr == nil && existing != nil {
				return existing, nil
			}
			return nil, err
		}
	} else {
		previous := row.Name
		row.Name, row.Token, row.Status = gateway.NewContainerName(), mcp.NewToken(), models.SandboxStatusCreating
		row.StartState, row.Error = models.SandboxStartNormal, ""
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
	repos, catalog := runtime.CloneReposWithRepositoryAuth(row.Repos, nil, s.repository)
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
		check(err)
		return
	}
	if err := s.waitProjectBridge(ctx, sb); err != nil {
		if destroyErr := s.mgr.DestroyByName(context.Background(), sb.ID); destroyErr != nil {
			check(err)
		} else {
			fail(err)
		}
		return
	}
	endpoint := sandboxapi.ResidentEndpoint{Host: sb.Host, ACPPort: sb.Port, CodeServerPort: sb.CodeServerPort}
	saved, err := records.CompleteStart(row.ID, row.Name, sb.ID, endpoint, row.GitBindingsFingerprint, time.Now())
	if err != nil {
		check(err)
		return
	}
	if saved {
		s.invokeConversationRecoveredHook(row.ID)
	}
}

// AcquireProject serializes recovery, then pins the guest while callers
// perform Git or setup work. Other chats can enter during a long script.
func (s *Service) AcquireProject(ctx context.Context, user, projectID string, repos []reporef.SessionRepo) (worktree.Client, func(), error) {
	row, err := s.ProjectSandbox(ctx, user, projectID, repos)
	if err != nil {
		return nil, nil, err
	}
	if row.Status == models.SandboxStatusCreating || row.Status == models.SandboxStatusPulling {
		if err := s.WaitReady(ctx, row.ID, nil); err != nil {
			return nil, nil, err
		}
	}
	release, err := s.lockSandboxRecovery(ctx, row.ID)
	if err != nil {
		return nil, nil, err
	}
	sb, _, err := s.ensureRunningLocked(ctx, row.ID)
	if err != nil {
		release()
		return nil, nil, fmt.Errorf("open project environment: %w", err)
	}
	s.mu.Lock()
	if s.projectUses == nil {
		s.projectUses = make(map[uint]int)
	}
	s.projectUses[row.ID]++
	s.mu.Unlock()
	release()
	return sb, sync.OnceFunc(func() {
		s.MarkModelActivity(row.ID)
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.projectUses[row.ID]--; s.projectUses[row.ID] == 0 {
			delete(s.projectUses, row.ID)
		}
	}), nil
}

// WorkspaceDir is the guest root from which all space paths are resolved.
func (s *Service) WorkspaceDir() string {
	if s.mgr != nil && s.mgr.WorkspaceDir != "" {
		return s.mgr.WorkspaceDir
	}
	return "/root/workspace"
}
