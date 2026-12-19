package folders

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/internal/folders/api"
	"github.com/cocofhu/grasp/internal/folders/internal/store"
	"github.com/cocofhu/grasp/internal/sandboxgw"
)

// ConfigureSetup stores commands in the owner's folder, never in a global
// project shared with other users. An empty command disables future setup.
func (s *Service) ConfigureSetup(ctx context.Context, user, folderID, _ string, in api.SetupConfig) (api.Folder, error) {
	if in.Script == nil || len(*in.Script) > 8192 || !utf8.ValidString(*in.Script) || strings.ContainsRune(*in.Script, 0) {
		return api.Folder{}, invalid("invalid setup script")
	}
	f, release, err := s.mutate(ctx, user, folderID)
	if err != nil {
		return api.Folder{}, err
	}
	defer release()
	if _, ok := baseOf(f, in.ProjectID); !ok {
		return api.Folder{}, invalid("unknown repository")
	}
	if f.SetupScripts == nil {
		f.SetupScripts = map[string]string{}
	}
	if strings.TrimSpace(*in.Script) == "" {
		delete(f.SetupScripts, in.ProjectID)
	} else {
		f.SetupScripts[in.ProjectID] = strings.ReplaceAll(*in.Script, "\r\n", "\n")
	}
	if err := s.store.SaveSetupConfig(ctx, &f); err != nil {
		return api.Folder{}, err
	}
	result, err := s.views(ctx, []store.Folder{f})
	if err != nil {
		return api.Folder{}, err
	}
	return result[0], nil
}

// Never infer Git readiness from the state of a project command. A session
// can start as soon as its checkouts are safe, even while dependencies install.
func (s *Service) planSetup(ctx context.Context, f store.Folder, t *store.TaskSpace, r *api.Repo, sb *sandboxgw.Sandbox) {
	tree, err := treeOf(f, *t, *r)
	var result sandboxgw.SetupResult
	if err == nil {
		result, err = sb.PopulateWorktree(ctx, tree)
	}
	run := &api.Setup{StartedAt: time.Now().UTC(), Copied: result.Copied}
	switch {
	case err != nil:
		run.State = api.SetupFailed
		run.Log = "Could not copy .worktreeinclude files. Check paths, ignore rules and file sizes."
	case f.SetupScripts[r.ProjectID] != "":
		run.State = api.SetupQueued
	case result.Copied > 0:
		run.State = api.SetupSucceeded
	default:
		r.Setup = nil
		return
	}
	r.Setup = run
}

const setupLease = 7 * time.Minute

func setupPending(job *api.Setup) bool {
	return job != nil && (job.State == api.SetupRunning || job.State == api.SetupQueued)
}

func setupActive(repo api.Repo) bool {
	return setupPending(repo.Setup) && time.Since(repo.Setup.StartedAt) < setupLease
}

// After a controller restart an expired attempt may have run. Never silently
// repeat commands with unknown outcomes. The owner can inspect and retry.
func exposeSetupProgress(t *store.TaskSpace) {
	for i, r := range t.Repos {
		if setupPending(r.Setup) && !setupActive(r) {
			failed := *r.Setup
			failed.State = api.SetupFailed
			failed.Log = "Setup was interrupted. Check the worktree before retrying."
			t.Repos[i].Setup = &failed
		}
	}
}

func (s *Service) RetrySetup(ctx context.Context, user, folderID, spaceID string, in api.SetupInput) (api.Space, error) {
	f, unlock, err := s.mutate(ctx, user, folderID)
	if err != nil {
		return api.Space{}, err
	}
	defer unlock()
	t, err := s.space(ctx, f, spaceID)
	if err != nil {
		return api.Space{}, err
	}
	r := findRepo(t, in.ProjectID)
	if t.ID == f.DefaultSpaceID || r == nil || !r.Ready {
		return api.Space{}, invalid("expected a prepared child checkout")
	}
	if r.Setup == nil || r.Setup.State == api.SetupSucceeded || setupActive(*r) {
		return spaceView(t), nil
	}
	sb, release, err := s.open(ctx, f)
	if err != nil {
		return api.Space{}, err
	}
	defer release()
	s.planSetup(ctx, f, &t, r, sb)
	if err := s.store.SaveProgress(ctx, &t); err != nil {
		return api.Space{}, err
	}
	s.launchSetups(f, t)
	return spaceView(t), nil
}

func (s *Service) launchSetups(f store.Folder, t store.TaskSpace) {
	for _, r := range t.Repos {
		if setupActive(r) && r.Setup.State == api.SetupQueued {
			go s.runSetup(f.Owner, f.ID, t.ID, r.ProjectID, r.Setup.StartedAt)
		}
	}
}

// Serialize the claim and result with folder mutations, never the execution.
// The revision check in SaveProgress also fences a second control plane.
func (s *Service) setupStep(ctx context.Context, user, folderID, spaceID, project string, started time.Time, from api.WorktreeSetupState, change func(store.Folder, store.TaskSpace, *api.Repo)) error {
	f, unlock, err := s.mutate(ctx, user, folderID)
	if err != nil {
		return err
	}
	defer unlock()
	t, err := s.space(ctx, f, spaceID)
	if err != nil {
		return err
	}
	r := findRepo(t, project)
	if r == nil || r.Setup == nil || r.Setup.State != from || !r.Setup.StartedAt.Equal(started) {
		return conflict("setup attempt changed")
	}
	change(f, t, r)
	return s.store.SaveProgress(ctx, &t)
}

func (s *Service) runSetup(user, folderID, spaceID, project string, started time.Time) {
	ctx, cancel := context.WithDeadline(context.Background(), started.Add(6*time.Minute))
	defer cancel()
	var tree sandboxgw.Worktree
	var folder store.Folder
	var treeErr error
	err := s.setupStep(ctx, user, folderID, spaceID, project, started, api.SetupQueued, func(f store.Folder, t store.TaskSpace, r *api.Repo) {
		folder = f
		tree, treeErr = treeOf(f, t, *r)
		r.Setup.State = api.SetupRunning
	})
	if err != nil {
		return
	}
	var result sandboxgw.SetupResult
	script := folder.SetupScripts[project]
	if treeErr != nil {
		err = treeErr
	} else if script != "" {
		var sb *sandboxgw.Sandbox
		var release func()
		sb, release, err = s.open(ctx, folder)
		if err == nil {
			result, err = sb.RunWorktreeSetup(ctx, tree, script)
			release()
		}
	}
	finish, done := context.WithTimeout(context.Background(), 30*time.Second)
	defer done()
	if saveErr := s.setupStep(finish, user, folderID, spaceID, project, started, api.SetupRunning, func(_ store.Folder, _ store.TaskSpace, r *api.Repo) {
		r.Setup.State = api.SetupSucceeded
		r.Setup.Log = result.Log
		if err != nil || result.Failed {
			r.Setup.State = api.SetupFailed
		}
		if err != nil {
			r.Setup.Log = "Setup could not finish. Check the sandbox and retry."
		}
	}); saveErr != nil {
		// Do not log commands or output. An uncertain completion can be
		// retried explicitly by the owner after the lease expires.
		log.Warn().Str("space", spaceID).Str("project", project).Msg("could not persist worktree setup result")
	}
}
