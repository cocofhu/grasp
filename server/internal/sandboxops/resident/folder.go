package resident

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"time"

	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/runtime"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

// SetFolderValidator wires the Git owner into cold restore before the first
// command can run on the new guest.
func (s *Service) SetFolderValidator(validate func(context.Context, string, string, *sandbox.Sandbox) error) {
	s.validateWorkspace = validate
}

// FolderSandbox allocates compute independently of agents. No conversation
// profile, token or provider is used to bootstrap the shared container.
func (s *Service) FolderSandbox(ctx context.Context, user, folderID string, repos []models.SessionRepo) (*sandboxrecord.Resident, error) {
	if folderID == "" || user == "" {
		return nil, errors.New("missing folder ownership")
	}
	release, err := acquireLock(ctx, &s.folderStarts, folderID)
	if err != nil {
		return nil, err
	}
	defer release()
	records := sandboxrecords.NewRecords(s.db)
	row, err := records.FolderResident(ctx, user, folderID)
	if err != nil {
		return nil, err
	}
	if row != nil && (row.Status != models.SandboxStatusError || row.ACPPort != 0 || len(row.RecoveryPoints) > 0) {
		if row.CleanupPending || row.Status == models.SandboxStatusDeleting {
			return nil, errors.New("folder environment unavailable")
		}
		return row, nil
	}
	if row == nil {
		row = &sandboxrecord.Resident{FolderID: &folderID, FolderOwner: user, Name: sandbox.NewContainerName(), Token: mcp.NewToken(), Repos: repos, RepoURL: firstRepoURL(repos), Purpose: models.SandboxPurposeSolo, Status: models.SandboxStatusCreating}
		if err := s.createSandboxRow(row); err != nil {
			if existing, getErr := records.FolderResident(ctx, user, folderID); getErr == nil && existing != nil {
				return existing, nil
			}
			return nil, err
		}
	} else {
		row.Name, row.Token, row.Status = sandbox.NewContainerName(), mcp.NewToken(), models.SandboxStatusCreating
		if err := records.RetryFolderStart(ctx, row); err != nil {
			return nil, err
		}
	}
	go s.startFolder(*row)
	return row, nil
}

func (s *Service) folderSpec(row *sandboxrecord.Resident, recovering bool) (sandbox.Spec, error) {
	env := maps.Clone(s.env)
	if env == nil {
		env = map[string]string{}
	}
	sandbox.ApplyPasswords(env, row.Token)
	repos, catalog := runtime.CloneReposWithProjectAuth(row.Repos, nil, s.project)
	creds, err := runtime.ResolveRepoCredentials(catalog, s.gitCredential)
	if err != nil {
		return sandbox.Spec{}, err
	}
	// Recovery restores even dirty working trees from a complete archive.
	delete(env, "GIT_REPOS")
	if !recovering {
		sandbox.ApplyRepoEnv(env, repos)
	}
	spec := sandbox.Spec{Name: row.Name, Env: env, GitCredentials: creds}
	return spec.ForFolder(), nil
}

func (s *Service) startFolder(row sandboxrecord.Resident) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	records := sandboxrecords.NewRecords(s.db)
	fail := func(err error) {
		_ = records.FailStart(row.ID, truncErr(err), time.Now())
		s.invokeSoloRecoveredHook(row.ID)
	}
	spec, err := s.folderSpec(&row, false)
	if err != nil {
		fail(err)
		return
	}
	sb, err := s.mgr.Create(ctx, spec)
	if err != nil {
		fail(err)
		return
	}
	err = s.waitFolderBridge(ctx, sb)
	if err == nil {
		endpoint := sandboxapi.ResidentEndpoint{Host: sb.Host, ACPPort: sb.Port, CodeServerPort: sb.CodeServerPort}
		var saved bool
		saved, err = records.CompleteStart(row.ID, sb.Name, endpoint, gitBindingsFingerprint(spec.GitCredentials), time.Now())
		if err == nil && !saved {
			err = errors.New("folder reservation lost")
		}
	}
	if err != nil {
		sb.Destroy(context.Background())
		fail(err)
		return
	}
	s.invokeSoloRecoveredHook(row.ID)
}

// AcquireFolder holds the lifecycle lock only for a Git operation. Running
// conversations remain independent, including those using the same checkout.
func (s *Service) AcquireFolder(ctx context.Context, user, folderID string, repos []models.SessionRepo) (*sandbox.Sandbox, func(), error) {
	row, err := s.FolderSandbox(ctx, user, folderID, repos)
	if err != nil {
		return nil, nil, err
	}
	if row.Status == models.SandboxStatusCreating || row.Status == models.SandboxStatusPulling {
		if err := s.WaitReady(ctx, row.ID, nil); err != nil {
			return nil, nil, err
		}
	}
	release, err := s.lockSoloRecovery(ctx, row.ID)
	if err != nil {
		return nil, nil, err
	}
	sb, _, err := s.ensureRunningLocked(ctx, row.ID)
	if err != nil {
		release()
		return nil, nil, fmt.Errorf("open folder environment: %w", err)
	}
	return sb, func() { s.MarkModelActivity(row.ID); release() }, nil
}

// WorkspaceDir is the guest root from which all space paths are resolved.
func (s *Service) WorkspaceDir() string {
	if s.mgr != nil && s.mgr.WorkspaceDir != "" {
		return s.mgr.WorkspaceDir
	}
	return "/root/workspace"
}
