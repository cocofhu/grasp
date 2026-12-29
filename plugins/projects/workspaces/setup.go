package projects

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/worktree"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/internal/store"
)

// ConfigureSetup stores commands in the owner's project, never in a global
// repository shared with other users. An empty command disables future setup.
func (s *Service) ConfigureSetup(ctx context.Context, user, projectID string, in api.SetupConfig) (api.Project, error) {
	if in.Script == nil || len(*in.Script) > 8192 || !utf8.ValidString(*in.Script) || strings.ContainsRune(*in.Script, 0) {
		return api.Project{}, invalid("invalid setup script")
	}
	project, release, err := s.mutate(ctx, user, projectID)
	if err != nil {
		return api.Project{}, err
	}
	defer release()
	if _, ok := baseOf(project, in.RepositoryID); !ok {
		return api.Project{}, invalid("unknown repository")
	}
	if project.SetupScripts == nil {
		project.SetupScripts = map[string]string{}
	}
	if strings.TrimSpace(*in.Script) == "" {
		delete(project.SetupScripts, in.RepositoryID)
	} else {
		project.SetupScripts[in.RepositoryID] = strings.ReplaceAll(*in.Script, "\r\n", "\n")
	}
	if err := s.store.SaveSetupConfig(ctx, &project, func(tx context.Context) error {
		return s.recordAccess(tx, api.AccessEvent{Actor: user, ProjectID: project.ID, Action: "project.setup.change"})
	}); err != nil {
		return api.Project{}, err
	}
	result, err := s.views(ctx, []store.Project{project})
	if err != nil {
		return api.Project{}, err
	}
	return result[0], nil
}

// Never infer Git readiness from the state of a repository command. A session
// can start as soon as its checkouts are safe, even while dependencies install.
func (s *Service) planSetup(ctx context.Context, project store.Project, t *store.TaskSpace, r *api.Repo, sb worktree.Checkout) {
	tree, err := treeOf(project, *t, *r)
	var result worktree.SetupResult
	if err == nil {
		result, err = sb.PopulateWorktree(ctx, tree)
	}
	run := &api.Setup{Copied: result.Copied}
	delete(t.QueuedScripts, r.RepositoryID)
	switch {
	case err != nil:
		run.State = api.SetupFailed
		run.Log = "Could not copy .worktreeinclude files. Check paths, ignore rules and file sizes."
	case result.Failed:
		run.State, run.Log = api.SetupFailed, result.Log
	default:
		// Copying is complete. The commit transaction will choose the script.
		run.State = api.SetupSucceeded
	}
	r.Setup = run
}

const setupLease = 7 * time.Minute

// Renew only jobs planned by the current checkout. A stale or running
// command from a previous attempt keeps its own deadline.
func refreshQueuedSetups(jobs []*api.Setup) {
	for _, job := range jobs {
		job.StartedAt = time.Time{}
	}
}

func setupPending(job *api.Setup) bool {
	return job != nil && (job.State == api.SetupRunning || job.State == api.SetupQueued)
}

func setupActive(repo api.Repo, now time.Time) bool {
	return setupPending(repo.Setup) && now.Before(repo.Setup.StartedAt.Add(setupLease))
}

func (s *Service) setupClock(ctx context.Context, spaces ...store.TaskSpace) (time.Time, error) {
	for _, sp := range spaces {
		for _, r := range sp.Repos {
			if setupPending(r.Setup) {
				return s.store.Now(ctx)
			}
		}
	}
	return time.Time{}, nil
}

func (s *Service) setupView(ctx context.Context, t store.TaskSpace) (api.Space, error) {
	now, err := s.setupClock(ctx, t)
	if err != nil {
		return api.Space{}, err
	}
	exposeSetupProgress(&t, now)
	return spaceView(t), nil
}

// After a controller restart an expired attempt may have run. Never silently
// repeat commands with unknown outcomes. The owner can inspect and retry.
func exposeSetupProgress(t *store.TaskSpace, now time.Time) {
	for i, r := range t.Repos {
		if r.Setup != nil && r.Setup.State == api.SetupQueued && t.CheckoutUntil > now.Unix() {
			continue
		}
		if setupPending(r.Setup) && !setupActive(r, now) {
			failed := *r.Setup
			failed.State = api.SetupFailed
			failed.Log = "Setup was interrupted. Check the worktree before retrying."
			t.Repos[i].Setup = &failed
		}
	}
}

func (s *Service) RetrySetup(ctx context.Context, user, projectID, spaceID string, in api.SetupInput) (api.Space, error) {
	project, unlock, err := s.mutate(ctx, user, projectID)
	if err != nil {
		return api.Space{}, err
	}
	defer unlock()
	t, err := s.space(ctx, project, spaceID)
	if err != nil {
		return api.Space{}, err
	}
	r := findRepo(t, in.RepositoryID)
	if t.ID == project.DefaultSpaceID || r == nil || !r.Ready {
		return api.Space{}, invalid("expected a prepared child checkout")
	}
	now, err := s.setupClock(ctx, t)
	if err != nil {
		return api.Space{}, err
	}
	if r.Setup == nil || r.Setup.State == api.SetupSucceeded || setupActive(*r, now) {
		exposeSetupProgress(&t, now)
		return spaceView(t), nil
	}
	sb, release, err := s.open(ctx, project)
	if err != nil {
		return api.Space{}, err
	}
	defer release()
	s.planSetup(ctx, project, &t, r, sb)
	if err := s.store.SaveSetup(ctx, &t, r.RepositoryID); err != nil {
		return api.Space{}, err
	}
	s.launchSetups(project, t)
	return s.setupView(ctx, t)
}

// Stop prevents new setup workers from joining the group, cancels their
// sandbox calls and waits for them to release their leases before teardown.
func (s *Service) Stop() {
	s.setupMu.Lock()
	s.cancelSetups()
	s.setupMu.Unlock()
	s.setupWG.Wait()
}

func (s *Service) launchSetups(project store.Project, t store.TaskSpace) {
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	if s.setupCtx.Err() != nil {
		return
	}
	for _, r := range t.Repos {
		if r.Setup != nil && r.Setup.State == api.SetupQueued {
			repository, started := r.RepositoryID, r.Setup.StartedAt
			s.setupWG.Go(func() {
				s.runSetup(project.Owner, project.ID, t.ID, repository, started)
			})
		}
	}
}

// Match the exact attempt under a short row lock. A second controller
// cannot execute an already claimed command or overwrite a later retry.
func (s *Service) setupStep(projectID, spaceID, repository string, started time.Time, from api.WorktreeSetupState, change func(store.TaskSpace, *api.Repo, time.Time)) error {
	ctx, cancel := context.WithTimeout(s.setupCtx, 30*time.Second)
	defer cancel()
	return s.store.UpdateSetup(ctx, projectID, spaceID, func(t *store.TaskSpace, now time.Time) error {
		r := findRepo(*t, repository)
		if r == nil || !r.Ready || !setupActive(*r, now) || r.Setup.State != from || !r.Setup.StartedAt.Equal(started) {
			return conflict("setup attempt changed")
		}
		change(*t, r, now)
		return nil
	})
}

func (s *Service) runSetup(user, projectID, spaceID, repository string, queued time.Time) {
	project, unlock, err := s.mutate(s.setupCtx, user, projectID)
	if err != nil {
		return
	}
	var tree worktree.Tree
	var treeErr error
	var started time.Time
	var script string
	err = s.setupStep(projectID, spaceID, repository, queued, api.SetupQueued, func(t store.TaskSpace, r *api.Repo, now time.Time) {
		script = t.QueuedScripts[repository]
		delete(t.QueuedScripts, repository)
		if script == "" {
			r.Setup.State = api.SetupFailed
			r.Setup.Log = "The queued setup script is unavailable. Check the project settings and retry."
			return
		}
		tree, treeErr = treeOf(project, t, *r)
		// Other repositories can take minutes to check out. The command's
		// lease and execution budget start only when the worker claims it.
		started = now
		r.Setup.StartedAt = started
		r.Setup.State = api.SetupRunning
	})
	unlock()
	if err != nil || script == "" {
		return
	}
	ctx, cancel := context.WithTimeout(s.setupCtx, 6*time.Minute)
	defer cancel()
	var result worktree.SetupResult
	err = treeErr
	if treeErr == nil {
		var sb worktree.Checkout
		var release func()
		sb, release, err = s.open(ctx, project)
		if err == nil {
			if !s.canDispatchSetup(ctx, projectID, spaceID, repository, started) {
				release()
				return
			}
			result, err = sb.RunWorktreeSetup(ctx, tree, script)
			release()
			// A lost reply does not establish that Bash has exited. Keep
			// the original lease. A confirmed nonzero exit is a result.
			if err != nil {
				return
			}
		}
	}
	if s.setupCtx.Err() != nil {
		return
	}
	if saveErr := s.setupStep(projectID, spaceID, repository, started, api.SetupRunning, func(_ store.TaskSpace, r *api.Repo, _ time.Time) {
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
		log.Warn().Str("space", spaceID).Str("repository", repository).Msg("could not persist worktree setup result")
	}
}

// Acquiring a sandbox may outlive the attempt. Recheck ownership and expiry
// directly before dispatch, without holding a database transaction over SSH.
func (s *Service) canDispatchSetup(ctx context.Context, projectID, spaceID, repository string, started time.Time) bool {
	t, err := s.store.Space(ctx, projectID, spaceID)
	if err != nil || t.RemovalID != "" {
		return false
	}
	r := findRepo(t, repository)
	if r == nil || !r.Ready || r.Setup == nil || r.Setup.State != api.SetupRunning || !r.Setup.StartedAt.Equal(started) {
		return false
	}
	now, err := s.store.Now(ctx)
	return err == nil && ctx.Err() == nil && setupActive(*r, now)
}
