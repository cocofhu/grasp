package folders

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"unicode"

	"github.com/google/uuid"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/codehosting"
	"github.com/cocofhu/grasp/internal/folders/api"
	"github.com/cocofhu/grasp/internal/folders/internal/store"
	"github.com/cocofhu/grasp/internal/repository"
	"github.com/cocofhu/grasp/internal/sandboxgw"
)

// These transport and guest errors can leave a checkout without a confirmed receipt.
const (
	checkoutUnavailable     = "unavailable"
	checkoutFailed          = "gitFailed"
	checkoutUnsafeDirectory = "unsafeDirectory"
)

// mutate serializes folder metadata changes and repeated requests in a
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

func (s *Service) CreateSpace(ctx context.Context, user, folderID string, in api.SpaceInput) (api.Space, error) {
	f, unlock, err := s.mutate(ctx, user, folderID)
	if err != nil {
		return api.Space{}, err
	}
	defer unlock()
	in.Name = strings.TrimSpace(in.Name)
	if !validRequest(in.RequestID, in.Name) {
		return api.Space{}, invalid("expected request UUID and workspace name")
	}
	signature := digest(in)
	existing, ok, err := s.store.ByRequest(ctx, f.ID, in.RequestID)
	if err != nil {
		return api.Space{}, err
	}
	if ok {
		if existing.Digest != signature {
			return api.Space{}, conflict("request ID reused for a different workspace")
		}
		return spaceView(existing), nil
	}
	parent, err := s.space(ctx, f, in.ParentID)
	if err != nil {
		return api.Space{}, err
	}
	if !parent.Ready {
		return api.Space{}, conflict("parent workspace is not ready")
	}
	t := store.TaskSpace{ID: uuid.NewString(), FolderID: f.ID, RequestID: in.RequestID, Digest: signature, ParentID: parent.ID, Name: in.Name}
	t.Repos, err = s.members(&f, parent, in)
	if err != nil {
		return api.Space{}, err
	}
	if err := s.publish(ctx, t.Repos, func(tx context.Context) error {
		return s.store.AddSpace(tx, &f, &t)
	}); err != nil {
		return api.Space{}, err
	}
	return s.prepare(ctx, f, parent, &t, nil)
}

// branchName avoids ref path separators, punctuation reserved by Git and
// filesystem component limits, while keeping non-Latin task names readable.
func branchName(name string) string {
	var out strings.Builder
	separator := false
	for _, r := range name {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			separator = out.Len() > 0
			continue
		}
		if separator {
			out.WriteByte('-')
			separator = false
		}
		out.WriteRune(unicode.ToLower(r))
		if out.Len() >= 180 {
			break
		}
	}
	if out.Len() == 0 {
		return "workspace"
	}
	return out.String()
}

func (s *Service) members(f *store.Folder, parent store.TaskSpace, in api.SpaceInput) ([]api.Repo, error) {
	picks := in.Repos
	if picks == nil {
		for _, r := range parent.Repos {
			if r.Ready {
				picks = append(picks, api.Pick{ProjectID: r.ProjectID})
			}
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
		auto := branch == ""
		if auto {
			branch = branchName(in.Name)
		}
		members = append(members, api.Repo{ProjectID: r.ProjectID, Name: r.Name, RepoDirName: r.RepoDirName,
			Branch: branch, AutoBranch: auto, Required: picks[i].Required, BaseRef: strings.TrimSpace(picks[i].BaseRef)})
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
	if t.Ready && len(in.Repos) == 0 && len(in.Exclude) == 0 && !slices.ContainsFunc(t.Repos, func(r api.Repo) bool { return !r.Ready }) {
		return spaceView(t), nil
	}
	exclude := make(map[string]bool, len(in.Exclude))
	for _, id := range in.Exclude {
		member := findRepo(t, id)
		if exclude[id] || member == nil || member.Ready {
			return api.Space{}, invalid("exclude must select failed members only")
		}
		exclude[id] = true
	}
	if len(exclude) > 0 {
		if len(exclude) == len(t.Repos) {
			return api.Space{}, invalid("cannot exclude every repository")
		}
		if err := s.checkExcluded(ctx, f, t, exclude); err != nil {
			return api.Space{}, err
		}
		t.Repos = slices.DeleteFunc(t.Repos, func(r api.Repo) bool { return exclude[r.ProjectID] })
		t.Ready = complete(&t)
	}
	retry := make(map[string]bool, len(in.Repos))
	for _, pick := range in.Repos {
		member := findRepo(t, pick.ProjectID)
		if retry[pick.ProjectID] || member == nil || member.Ready {
			return api.Space{}, invalid("retry must select failed members only")
		}
		retry[pick.ProjectID] = true
		applyRetryPick(member, pick)
	}
	parent, err := s.space(ctx, f, t.ParentID)
	if err != nil {
		return api.Space{}, err
	}
	if len(exclude) > 0 {
		if err := s.store.SaveSelection(ctx, &f, &t); err != nil {
			return api.Space{}, err
		}
		if len(retry) == 0 {
			s.launchSetups(f, t)
			return spaceView(t), nil
		}
	} else if len(retry) > 0 {
		if err := s.store.SaveProgress(ctx, &t); err != nil {
			return api.Space{}, err
		}
	}
	return s.prepare(ctx, f, parent, &t, retry)
}

func applyRetryPick(member *api.Repo, pick api.RetryPick) {
	if branch := strings.TrimSpace(pick.Branch); branch != "" {
		member.Branch = branch
		member.AutoBranch = false
	}
	if pick.BaseRef == nil {
		return
	}
	ref := strings.TrimSpace(*pick.BaseRef)
	if ref == "" || ref != member.BaseRef {
		member.BaseRef = ref
		member.BaseSHA = ""
	}
}

// Only uncertain checkouts need a sandbox read. A confirmed branch or base
// error remains excludable offline. Never orphan files after a lost reply.
func (s *Service) checkExcluded(ctx context.Context, f store.Folder, t store.TaskSpace, exclude map[string]bool) error {
	var checks []sandboxgw.CheckoutInput
	for _, member := range t.Repos {
		if !exclude[member.ProjectID] {
			continue
		}
		switch member.Error {
		case "", checkoutUnavailable, checkoutFailed, checkoutUnsafeDirectory:
			tree, err := treeOf(f, t, member)
			if err != nil {
				return err
			}
			checks = append(checks, sandboxgw.CheckoutInput{Worktree: tree, AutoBranch: member.AutoBranch})
		}
	}
	if len(checks) == 0 {
		return nil
	}
	sb, release, err := s.open(ctx, f)
	if err != nil {
		return err
	}
	defer release()
	for _, check := range checks {
		receipt, err := sb.CheckoutReceipt(ctx, check)
		if err != nil || receipt.BaseSHA != "" {
			return conflict("checkout may already exist. Retry the repository before excluding it")
		}
	}
	return nil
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
	// An explicitly empty workspace has its own directory-only preparation.
	// Never turn an all-failed selection into one, even if every pick was optional.
	anyReady := false
	for _, r := range t.Repos {
		if r.Ready {
			anyReady = true
		} else if r.Required == nil || *r.Required || r.Error == "" {
			return false
		}
	}
	return anyReady
}

func (s *Service) prepare(ctx context.Context, f store.Folder, parent store.TaskSpace, t *store.TaskSpace, retry map[string]bool) (api.Space, error) {
	sb, release, err := s.open(ctx, f)
	if err != nil {
		return s.recordFailure(ctx, t, retry)
	}
	defer release()
	if len(t.Repos) == 0 {
		result, err := sb.PrepareWorktree(ctx, sandboxgw.CheckoutInput{Worktree: sandboxgw.Worktree{SpaceID: t.ID}})
		if err != nil || result.Error != "" {
			return s.recordFailure(ctx, t, retry)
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
		if r.Ready || len(retry) > 0 && !retry[r.ProjectID] {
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
			r.Error = checkoutUnavailable
		} else {
			applyCheckoutResult(r, result)
		}
		if r.Ready {
			ready[r.ProjectID] = true
			s.planSetup(ctx, f, t, r, sb)
		}
		t.Ready = complete(t)
		if err := s.store.SaveProgress(ctx, t); err != nil {
			return api.Space{}, err
		}
	}
	s.launchSetups(f, *t)
	return spaceView(*t), nil
}

func applyCheckoutResult(r *api.Repo, result sandboxgw.CheckoutResult) {
	r.Error = result.Error
	if result.BaseSHA != "" {
		r.BaseSHA = result.BaseSHA
	}
	r.SkippedFiles = result.Skipped
	r.SkippedTruncated = result.Truncated
	r.SkippedChanges = len(result.Skipped) > 0
	r.Ready = result.Error == "" && result.BaseSHA != ""
	if !r.Ready && r.Error == "" {
		r.Error = checkoutFailed
	}
	if r.Ready && result.Branch != "" {
		r.Branch = result.Branch
	}
}

func (s *Service) recordFailure(ctx context.Context, t *store.TaskSpace, retry map[string]bool) (api.Space, error) {
	for i := range t.Repos {
		if !t.Repos[i].Ready && (len(retry) == 0 || retry[t.Repos[i].ProjectID]) {
			t.Repos[i].Error = checkoutUnavailable
		}
	}
	t.Ready = complete(t)
	return spaceView(*t), s.store.SaveProgress(ctx, t)
}

func (s *Service) checkout(f store.Folder, parent, t store.TaskSpace, member api.Repo) (sandboxgw.CheckoutInput, error) {
	tree, err := treeOf(f, t, member)
	if err != nil {
		return sandboxgw.CheckoutInput{}, err
	}
	project, err := s.projects.Get(member.ProjectID)
	if err != nil {
		return sandboxgw.CheckoutInput{}, err
	}
	if project.RepoURL != tree.URL {
		return sandboxgw.CheckoutInput{}, conflict("repository location changed")
	}
	input := sandboxgw.CheckoutInput{Worktree: tree, BaseRef: member.BaseRef, AutoBranch: member.AutoBranch, DefaultBranch: project.DefaultBranch}
	if origin := findRepo(parent, member.ProjectID); origin != nil && origin.Ready {
		if parent.ID != f.DefaultSpaceID {
			tree, err := treeOf(f, parent, *origin)
			if err != nil {
				return sandboxgw.CheckoutInput{}, err
			}
			input.From = &tree
		}
		return input, nil
	}
	input.NewRepo = true
	input.CommitName, input.CommitEmail = project.CommitName, project.CommitEmail
	return input, nil
}
