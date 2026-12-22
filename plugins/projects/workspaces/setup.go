package projects

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/internal/worktree"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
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
	if err := s.store.SaveSetupConfig(ctx, &project); err != nil {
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
	run := &api.Setup{StartedAt: time.Now().UTC(), Copied: result.Copied}
	delete(t.QueuedScripts, r.RepositoryID)
	switch {
	case err != nil:
		run.State = api.SetupFailed
		run.Log = "Could not copy .worktreeinclude files. Check paths, ignore rules and file sizes."
	case result.Failed:
		run.State, run.Log = api.SetupFailed, result.Log
	case project.SetupScripts[r.RepositoryID] != "":
		// Another controller may edit project settings before a later
		// checkout finishes. Only an explicit retry takes a new snapshot.
		if t.QueuedScripts == nil {
			t.QueuedScripts = make(map[string]string)
		}
		t.QueuedScripts[r.RepositoryID] = project.SetupScripts[r.RepositoryID]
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

// Renew only jobs planned by the current checkout. A stale or running
// command from a previous attempt keeps its own deadline.
func refreshQueuedSetups(jobs []*api.Setup) {
	now := time.Now().UTC()
	for _, job := range jobs {
		job.StartedAt = now
	}
}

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
		if r.Setup != nil && r.Setup.State == api.SetupQueued && t.CheckoutUntil > time.Now().Unix() {
			continue
		}
		if setupPending(r.Setup) && !setupActive(r) {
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
	if r.Setup == nil || r.Setup.State == api.SetupSucceeded || setupActive(*r) {
		return spaceView(t), nil
	}
	sb, release, err := s.open(ctx, project)
	if err != nil {
		return api.Space{}, err
	}
	defer release()
	s.planSetup(ctx, project, &t, r, sb)
	if err := s.store.SaveProgress(ctx, &t); err != nil {
		return api.Space{}, err
	}
	s.launchSetups(project, t)
	return spaceView(t), nil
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
		if setupActive(r) && r.Setup.State == api.SetupQueued {
			repository, started := r.RepositoryID, r.Setup.StartedAt
			s.setupWG.Go(func() {
				s.runSetup(project.Owner, project.ID, t.ID, repository, started)
			})
		}
	}
}

// Match the exact attempt under a short row lock. A second controller
// cannot execute an already claimed command or overwrite a later retry.
func (s *Service) setupStep(projectID, spaceID, repository string, started time.Time, from api.WorktreeSetupState, change func(store.TaskSpace, *api.Repo)) error {
	ctx, cancel := context.WithTimeout(s.setupCtx, 30*time.Second)
	defer cancel()
	return s.store.UpdateSetup(ctx, projectID, spaceID, func(t *store.TaskSpace) error {
		r := findRepo(*t, repository)
		if r == nil || !r.Ready || r.Setup == nil || r.Setup.State != from || !r.Setup.StartedAt.Equal(started) {
			return conflict("setup attempt changed")
		}
		change(*t, r)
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
	err = s.setupStep(projectID, spaceID, repository, queued, api.SetupQueued, func(t store.TaskSpace, r *api.Repo) {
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
		started = time.Now().UTC()
		r.Setup.StartedAt = started
		r.Setup.State = api.SetupRunning
	})
	unlock()
	if err != nil || script == "" {
		return
	}
	ctx, cancel := context.WithDeadline(s.setupCtx, started.Add(6*time.Minute))
	defer cancel()
	var result worktree.SetupResult
	if treeErr != nil {
		err = treeErr
	} else {
		var sb worktree.Checkout
		var release func()
		sb, release, err = s.open(ctx, project)
		if err == nil {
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
	if saveErr := s.setupStep(projectID, spaceID, repository, started, api.SetupRunning, func(_ store.TaskSpace, r *api.Repo) {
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
