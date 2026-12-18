package folders

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/codehosting"
	"github.com/cocofhu/grasp/internal/folders/api"
	"github.com/cocofhu/grasp/internal/folders/internal/store"
	"github.com/cocofhu/grasp/internal/repository"
	"github.com/cocofhu/grasp/internal/sandboxgw"
)

// mutate serializes folder metadata changes and repeated confirmations in a
// server process. Database revisions fence writes from another instance. A
// chat does not acquire this guard to invoke its CLI or edit files.
func (s *Service) mutate(ctx context.Context, user, id string) (store.Folder, func(), error) {
	if id == "" {
		return store.Folder{}, nil, invalid("folder ID required")
	}
	for {
		wait := make(chan struct{})
		actual, busy := s.mutations.LoadOrStore(id, wait)
		if !busy {
			release := func() { s.mutations.Delete(id); close(wait) }
			f, err := s.folder(ctx, user, id)
			if err != nil {
				release()
				return store.Folder{}, nil, err
			}
			return f, release, nil
		}
		select {
		case <-ctx.Done():
			return store.Folder{}, nil, ctx.Err()
		case <-actual.(chan struct{}):
		}
	}
}

// CheckSpace validates a proposed directory without locking a decision or
// acquiring a sandbox. Recheck at publication since a project can disappear.
func (s *Service) CheckSpace(ctx context.Context, user, folderID string, in api.SpaceInput) error {
	f, err := s.folder(ctx, user, folderID)
	if err != nil {
		return err
	}
	_, err = s.planSpace(ctx, &f, in)
	return err
}

type spacePlan struct {
	parent   store.TaskSpace
	child    store.TaskSpace
	existing bool
}

func (s *Service) planSpace(ctx context.Context, f *store.Folder, in api.SpaceInput) (spacePlan, error) {
	in.Name = strings.TrimSpace(in.Name)
	if !validRequest(in.RequestID, in.Name) {
		return spacePlan{}, invalid("expected request UUID and workspace name")
	}
	existing, ok, err := s.store.ByRequest(ctx, f.ID, in.RequestID)
	if err != nil {
		return spacePlan{}, err
	}
	if ok {
		if existing.Digest != digest(in) {
			return spacePlan{}, conflict("request ID reused for a different workspace")
		}
		return spacePlan{child: existing, existing: true}, nil
	}
	// Only report a releasable rejection once the idempotency lookup
	// proves that no previous attempt published this workspace.
	parent, err := s.space(ctx, *f, in.ParentID)
	if err != nil {
		return spacePlan{}, &api.SpaceRejected{Cause: err}
	}
	if !parent.Ready {
		return spacePlan{}, &api.SpaceRejected{Cause: conflict("parent workspace is not ready")}
	}
	t := store.TaskSpace{FolderID: f.ID, RequestID: in.RequestID, Digest: digest(in), ParentID: parent.ID, Name: in.Name}
	t.Repos, err = s.members(f, parent, in)
	if err != nil {
		return spacePlan{}, &api.SpaceRejected{Cause: err}
	}
	return spacePlan{parent: parent, child: t}, nil
}

func (s *Service) CreateSpace(ctx context.Context, user, folderID string, in api.SpaceInput) (api.Space, error) {
	f, unlock, err := s.mutate(ctx, user, folderID)
	if err != nil {
		return api.Space{}, err
	}
	defer unlock()
	plan, err := s.planSpace(ctx, &f, in)
	if err != nil {
		return api.Space{}, err
	}
	if plan.existing {
		return spaceView(plan.child), nil
	}
	t := plan.child
	t.ID = uuid.NewString()
	if err := s.publish(ctx, t.Repos, func(tx context.Context) error {
		return s.store.AddSpace(tx, &f, &t)
	}); err != nil {
		// A missing catalog row means the transaction never reached AddSpace.
		// Keep any other (possibly ambiguous) commit outcome pinned for replay.
		var failure *apperr.Error
		if errors.As(err, &failure) && failure.Code == apperr.ProjectNotFound {
			return api.Space{}, &api.SpaceRejected{Cause: err}
		}
		return api.Space{}, err
	}
	return s.prepare(ctx, f, plan.parent, &t)
}

func (s *Service) members(f *store.Folder, parent store.TaskSpace, in api.SpaceInput) ([]api.Repo, error) {
	picks := in.Repos
	if picks == nil {
		for _, r := range parent.Repos {
			picks = append(picks, api.Pick{ProjectID: r.ProjectID})
		}
	}
	choices := make([]repository.RepoChoice, len(picks))
	for i, pick := range picks {
		choices[i].ProjectID = pick.ProjectID
	}
	selected, err := s.snapshot(choices)
	if err != nil {
		return nil, err
	}
	members := make([]api.Repo, 0, len(picks))
	for i, r := range selected {
		if base, known := baseOf(*f, r.ProjectID); known {
			if base.RepoURL != r.RepoURL || base.RepoDirName != r.RepoDirName {
				return nil, conflict("repository location changed")
			}
		} else {
			r.Position = len(f.Repos)
			f.Repos = append(f.Repos, r)
		}
		branch := strings.TrimSpace(picks[i].Branch)
		if branch == "" {
			branch = strings.TrimSpace(in.Branch)
		}
		if branch == "" {
			return nil, invalid("branch required for selected repositories")
		}
		members = append(members, api.Repo{ProjectID: r.ProjectID, Name: r.Name, RepoDirName: r.RepoDirName,
			Branch: branch, BaseRef: strings.TrimSpace(picks[i].BaseRef)})
	}
	return members, checkBases(f.Repos)
}

func findRepo(t store.TaskSpace, id string) *api.Repo {
	for i := range t.Repos {
		if t.Repos[i].ProjectID == id {
			return &t.Repos[i]
		}
	}
	return nil
}

func (s *Service) Retry(ctx context.Context, user, folderID, spaceID string, in api.RetryInput) (api.Space, error) {
	f, unlock, err := s.mutate(ctx, user, folderID)
	if err != nil {
		return api.Space{}, err
	}
	defer unlock()
	t, err := s.space(ctx, f, spaceID)
	if err != nil {
		return api.Space{}, err
	}
	if t.Ready {
		return spaceView(t), nil
	}
	seen := map[string]bool{}
	for _, pick := range in.Repos {
		member := findRepo(t, pick.ProjectID)
		if seen[pick.ProjectID] || member == nil || member.Ready {
			return api.Space{}, invalid("retry must select failed members only")
		}
		seen[pick.ProjectID] = true
		if branch := strings.TrimSpace(pick.Branch); branch != "" {
			member.Branch = branch
		}
		if pick.BaseRef != nil {
			ref := strings.TrimSpace(*pick.BaseRef)
			if ref == "" || ref != member.BaseRef {
				member.BaseRef = ref
				member.BaseSHA = ""
			}
		}
	}
	parent, err := s.space(ctx, f, t.ParentID)
	if err != nil {
		return api.Space{}, err
	}
	if len(in.Repos) > 0 {
		if err := s.store.SaveProgress(ctx, &t); err != nil {
			return api.Space{}, err
		}
	}
	return s.prepare(ctx, f, parent, &t)
}

func unavailable() error {
	return apperr.New(http.StatusServiceUnavailable, apperr.SandboxServiceUnavailable, "sandbox unavailable", nil)
}

func (s *Service) open(ctx context.Context, f store.Folder) (*sandboxgw.Sandbox, func(), error) {
	if s.acquire == nil {
		return nil, nil, unavailable()
	}
	repos, err := s.initialRepos(ctx, f)
	if err != nil {
		return nil, nil, err
	}
	sb, release, err := s.acquire(ctx, f.Owner, f.ID, repos)
	if err != nil {
		return nil, nil, err
	}
	if sb == nil || release == nil {
		if release != nil {
			release()
		}
		return nil, nil, unavailable()
	}
	return sb, release, nil
}

// Only installed projects belong in the credential catalog. A new project
// may be retried in isolation without invalidating the other checkouts.
func installed(spaces []store.TaskSpace) map[string]bool {
	ready := make(map[string]bool)
	for _, space := range spaces {
		for _, member := range space.Repos {
			if member.Ready {
				ready[member.ProjectID] = true
			}
		}
	}
	return ready
}

// New repositories need Git credentials even when the sandbox is already
// running. Never re-prime the whole sandbox to provision one more repository.
func (s *Service) refreshGit(ctx context.Context, f store.Folder, sb *sandboxgw.Sandbox, ready map[string]bool, candidate string) error {
	var credentials []sandboxgw.GitCredential
	for _, base := range f.Repos {
		if !ready[base.ProjectID] && base.ProjectID != candidate {
			continue
		}
		project, err := s.projects.Get(base.ProjectID)
		if err != nil {
			return err
		}
		if project.RepoURL != base.RepoURL {
			return conflict("repository location changed")
		}
		if project.CredentialID == "" {
			continue
		}
		item, err := codehosting.ResolveRepositoryCredential(base.RepoDirName, base.RepoURL, project.CredentialID, s.resolve)
		if err != nil {
			return apperr.Wrap(err, http.StatusBadRequest, apperr.CredentialInvalid, "repository credential unavailable", nil)
		}
		credentials = append(credentials, item)
	}
	if len(credentials) > 0 {
		return sb.RefreshFolderGit(ctx, credentials)
	}
	return nil
}

func complete(t *store.TaskSpace) bool {
	return !slices.ContainsFunc(t.Repos, func(r api.Repo) bool { return !r.Ready })
}

func (s *Service) prepare(ctx context.Context, f store.Folder, parent store.TaskSpace, t *store.TaskSpace) (api.Space, error) {
	sb, release, err := s.open(ctx, f)
	if err != nil {
		return s.recordFailure(ctx, t)
	}
	defer release()
	if len(t.Repos) == 0 {
		result, err := sb.PrepareWorktree(ctx, sandboxgw.CheckoutInput{Worktree: sandboxgw.Worktree{SpaceID: t.ID}})
		if err != nil || result.Error != "" {
			return s.recordFailure(ctx, t)
		}
		t.Ready = true
		return spaceView(*t), s.store.SaveProgress(ctx, t)
	}

	spaces, err := s.store.Spaces(ctx, []string{f.ID})
	if err != nil {
		return api.Space{}, err
	}
	ready := installed(spaces)
	for i := range t.Repos {
		r := &t.Repos[i]
		if r.Ready {
			continue
		}
		input, err := s.checkout(f, parent, *t, *r)
		if err == nil && input.NewRepo && !ready[r.ProjectID] {
			input.AllowClone = true
			err = s.refreshGit(ctx, f, sb, ready, r.ProjectID)
		}
		var result sandboxgw.CheckoutResult
		if err == nil {
			result, err = sb.PrepareWorktree(ctx, input)
		}
		if err != nil {
			r.Error = "unavailable"
		} else {
			r.Error = result.Error
			if result.BaseSHA != "" {
				r.BaseSHA = result.BaseSHA
			}
			r.SkippedFiles = result.Skipped
			r.SkippedTruncated = result.Truncated
			r.SkippedChanges = len(result.Skipped) > 0
			r.Ready = result.Error == "" && result.BaseSHA != ""
			if !r.Ready && r.Error == "" {
				r.Error = "gitFailed"
			}
		}
		if r.Ready {
			ready[r.ProjectID] = true
		}
		t.Ready = complete(t)
		if err := s.store.SaveProgress(ctx, t); err != nil {
			return api.Space{}, err
		}
	}
	return spaceView(*t), nil
}

func (s *Service) recordFailure(ctx context.Context, t *store.TaskSpace) (api.Space, error) {
	for i := range t.Repos {
		if !t.Repos[i].Ready {
			t.Repos[i].Error = "unavailable"
		}
	}
	return spaceView(*t), s.store.SaveProgress(ctx, t)
}

func (s *Service) checkout(f store.Folder, parent, t store.TaskSpace, member api.Repo) (sandboxgw.CheckoutInput, error) {
	tree, err := treeOf(f, t, member)
	if err != nil {
		return sandboxgw.CheckoutInput{}, err
	}
	input := sandboxgw.CheckoutInput{Worktree: tree, BaseRef: member.BaseRef}
	if origin := findRepo(parent, member.ProjectID); origin != nil {
		if parent.ID != f.DefaultSpaceID {
			tree, err := treeOf(f, parent, *origin)
			if err != nil {
				return sandboxgw.CheckoutInput{}, err
			}
			input.From = &tree
		}
		return input, nil
	}
	project, err := s.projects.Get(member.ProjectID)
	if err != nil {
		return sandboxgw.CheckoutInput{}, err
	}
	if project.RepoURL != tree.URL {
		return sandboxgw.CheckoutInput{}, conflict("repository location changed")
	}
	input.NewRepo = true
	input.DefaultBranch = project.DefaultBranch
	input.CommitName, input.CommitEmail = project.CommitName, project.CommitEmail
	return input, nil
}
