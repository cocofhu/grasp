package projects

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	workspaceapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/workspace"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/worktree"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/internal/store"
)

// These transport and guest errors can leave a checkout without a confirmed receipt.
const (
	checkoutUnavailable     = "unavailable"
	checkoutFailed          = "gitFailed"
	checkoutUnsafeDirectory = "unsafeDirectory"
)

// mutate serializes project metadata changes and repeated requests in a
// server process. Database revisions fence writes from another instance. A
// chat does not acquire this guard to invoke its CLI or edit files.
func (s *Service) mutate(ctx context.Context, user, projectID string) (store.Project, func(), error) {
	return s.mutateAs(ctx, user, projectID, s.project)
}

func (s *Service) mutateAs(ctx context.Context, user, projectID string, resolve func(context.Context, string, string) (store.Project, error)) (store.Project, func(), error) {
	if projectID == "" {
		return store.Project{}, nil, invalid("project ID required")
	}
	for {
		wait := make(chan struct{})
		actual, busy := s.mutations.LoadOrStore(projectID, wait)
		if !busy {
			release := func() { s.mutations.Delete(projectID); close(wait) }
			project, err := resolve(ctx, user, projectID)
			if err != nil {
				release()
				return store.Project{}, nil, err
			}
			return project, release, nil
		}
		select {
		case <-ctx.Done():
			return store.Project{}, nil, ctx.Err()
		case <-actual.(chan struct{}):
		}
	}
}

// RenameSpace changes only the display name. Creation retries still compare
// their original digest and return the current view of the same workspace.
func (s *Service) RenameSpace(ctx context.Context, user, projectID, spaceID string, in api.RenameSpaceInput) (api.Space, error) {
	project, unlock, err := s.mutate(ctx, user, projectID)
	if err != nil {
		return api.Space{}, err
	}
	defer unlock()
	name := strings.TrimSpace(in.Name)
	if spaceID == "" || !validName(name) || strings.ContainsAny(in.Name, "\r\n") || in.Revision == nil || *in.Revision < 0 {
		return api.Space{}, invalid("expected a workspace name and revision")
	}
	space, err := s.space(ctx, project, spaceID)
	if err != nil {
		return api.Space{}, err
	}
	if space.Name != name {
		if space.Revision != *in.Revision {
			return api.Space{}, conflict("workspace changed")
		}
		if err := s.store.RenameSpace(ctx, &space, name); err != nil {
			return api.Space{}, err
		}
	}
	return s.setupView(ctx, space)
}

func (s *Service) CreateSpace(ctx context.Context, user, projectID string, in api.SpaceInput) (api.Space, error) {
	project, unlock, err := s.mutateAs(ctx, user, projectID, func(ctx context.Context, actor, id string) (store.Project, error) {
		return s.executionProject(ctx, actor, id, false, true)
	})
	if err != nil {
		return api.Space{}, err
	}
	defer unlock()
	// Membership changes also advance the revision checked by AddSpace.
	// Avoid creating a workspace when the user must first confirm a new audience.
	if in.ExpectedShared != nil {
		enabled, err := s.CollaborationEnabled(ctx, project.ID)
		if err != nil {
			return api.Space{}, err
		}
		if enabled != *in.ExpectedShared {
			return api.Space{}, api.ErrSharingChanged
		}
		// The precondition does not alter the workspace's idempotency key.
		in.ExpectedShared = nil
	}
	shared := project.Owner != user
	result, err := s.createSpace(ctx, project, in, shared)
	if shared {
		return sharedSpace(result), err
	}
	return result, err
}

func (s *Service) createSpace(ctx context.Context, project store.Project, in api.SpaceInput, shared bool) (api.Space, error) {
	in.Name = strings.TrimSpace(in.Name)
	if !validRequest(in.RequestID, in.Name) {
		return api.Space{}, invalid("expected request UUID and workspace name")
	}
	signature := digest(struct {
		api.SpaceInput
		Source, Handoff string
		Isolated        bool
	}{in, in.SourceSpaceID, in.HandoffDigest, in.Isolated})
	existing, ok, err := s.store.ByRequest(ctx, project.ID, in.RequestID)
	if err != nil {
		return api.Space{}, err
	}
	if ok {
		if existing.Digest != signature {
			return api.Space{}, conflict("request ID reused for a different workspace")
		}
		if !existing.Ready && (existing.Kind == workspaceapi.WorkspaceIsolated || in.ReserveSession != nil) {
			source, err := s.checkoutSource(ctx, project, existing)
			if err != nil {
				return api.Space{}, err
			}
			return s.prepare(ctx, project, source, &existing, nil)
		}
		return s.setupView(ctx, existing)
	}
	source, err := s.space(ctx, project, in.SourceSpaceID)
	if err != nil {
		return api.Space{}, err
	}
	if !source.Ready {
		return api.Space{}, conflict("source workspace is not ready")
	}
	// A collaborator can branch an existing checkout, but can't enroll
	// repositories from the owner's catalog through the workspace endpoint.
	if shared {
		for _, pick := range in.Repos {
			member := findRepo(source, pick.RepositoryID)
			if member == nil || !member.Ready {
				return api.Space{}, invalid("choose a ready project repository")
			}
		}
	}
	t := store.TaskSpace{ID: uuid.NewString(), ProjectID: project.ID, RequestID: in.RequestID, Digest: signature, TaskID: uuid.NewString(), Kind: workspaceapi.WorkspaceDefault, Name: in.Name, SourceSpaceID: in.SourceSpaceID}
	if in.Isolated {
		if source.TaskID == "" || in.SourceSpaceID == "" || in.Repos != nil || in.Branch != "" {
			return api.Space{}, invalid("invalid chat workspace source")
		}
		t.TaskID, t.Kind = source.TaskID, workspaceapi.WorkspaceIsolated
	}
	t.Repos, err = s.members(&project, source, in)
	if err != nil {
		return api.Space{}, err
	}
	if err := s.publish(ctx, t.Repos, func(tx context.Context) error {
		return s.store.AddSpace(tx, &project, &t, in.ReserveSession)
	}); err != nil {
		return api.Space{}, err
	}
	return s.prepare(ctx, project, source, &t, nil)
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

func (s *Service) members(project *store.Project, source store.TaskSpace, in api.SpaceInput) ([]api.Repo, error) {
	picks := in.Repos
	if picks == nil {
		for _, r := range source.Repos {
			if r.Ready {
				picks = append(picks, api.Pick{RepositoryID: r.RepositoryID})
			}
		}
	}
	choices := make([]reporef.RepoChoice, len(picks))
	for i, pick := range picks {
		choices[i].RepositoryID = pick.RepositoryID
	}
	selected, err := s.snapshot(choices)
	if err != nil {
		return nil, err
	}
	members := make([]api.Repo, 0, len(picks))
	for i, r := range selected {
		if base, known := baseOf(*project, r.RepositoryID); known {
			if base.RepoURL != r.RepoURL || base.RepoDirName != r.RepoDirName {
				return nil, conflict("repository location changed")
			}
		} else {
			r.Position = len(project.Repos)
			project.Repos = append(project.Repos, r)
		}
		branch := strings.TrimSpace(picks[i].Branch)
		if branch == "" {
			branch = strings.TrimSpace(in.Branch)
		}
		auto := branch == ""
		if auto {
			branch = branchName(in.Name)
		}
		members = append(members, api.Repo{RepositoryID: r.RepositoryID, Name: r.Name, RepoDirName: r.RepoDirName,
			Branch: branch, AutoBranch: auto, Required: picks[i].Required, BaseRef: strings.TrimSpace(picks[i].BaseRef)})
	}
	return members, checkBases(project.Repos)
}

func findRepo(t store.TaskSpace, id string) *api.Repo {
	for i := range t.Repos {
		if t.Repos[i].RepositoryID == id {
			return &t.Repos[i]
		}
	}
	return nil
}

func (s *Service) Retry(ctx context.Context, user, projectID, spaceID string, in api.RetryInput) (api.Space, error) {
	project, unlock, err := s.mutate(ctx, user, projectID)
	if err != nil {
		return api.Space{}, err
	}
	defer unlock()
	t, err := s.space(ctx, project, spaceID)
	if err != nil {
		return api.Space{}, err
	}
	if t.Ready && len(in.Repos) == 0 && len(in.Exclude) == 0 && !slices.ContainsFunc(t.Repos, func(r api.Repo) bool { return !r.Ready }) {
		return s.setupView(ctx, t)
	}
	if t.Kind == workspaceapi.WorkspaceIsolated && (len(in.Repos) > 0 || len(in.Exclude) > 0) {
		return api.Space{}, invalid("retry the failed chat checkouts")
	}
	if err := s.excludeFailedRepos(ctx, project, &t, in.Exclude); err != nil {
		return api.Space{}, err
	}
	retry, err := s.retrySelection(ctx, &project, &t, in.Repos)
	if err != nil {
		return api.Space{}, err
	}
	var parent store.TaskSpace
	if t.ID != project.DefaultSpaceID {
		parent, err = s.checkoutSource(ctx, project, t)
		if err != nil {
			return api.Space{}, err
		}
	}
	// Pending linked worktrees always need a receipt check. Base clones
	// can still be corrected offline until a guest is actually acquired.
	if t.ID != project.DefaultSpaceID && (len(in.Exclude) == 0 || len(retry) > 0) {
		markPending(&t, retry, checkoutUnavailable)
	}
	if len(in.Exclude) > 0 || t.ID == project.DefaultSpaceID {
		if err := s.store.SaveSelection(ctx, &project, &t); err != nil {
			return api.Space{}, err
		}
		if len(in.Exclude) > 0 && len(retry) == 0 {
			s.launchSetups(project, t)
			return s.setupView(ctx, t)
		}
	} else if len(t.Repos) > 0 {
		if err := s.store.SaveProgress(ctx, &t); err != nil {
			return api.Space{}, err
		}
	}
	return s.prepare(ctx, project, parent, &t, retry)
}

func (s *Service) retrySelection(ctx context.Context, project *store.Project, t *store.TaskSpace, picks []api.RetryPick) (map[string]bool, error) {
	retry := make(map[string]bool, len(picks))
	changed := make(map[string]bool)
	original := *t
	original.Repos = slices.Clone(t.Repos)
	for _, pick := range picks {
		member := findRepo(*t, pick.RepositoryID)
		if retry[pick.RepositoryID] || member == nil || member.Ready {
			return nil, invalid("retry must select failed members only")
		}
		if t.ID == project.DefaultSpaceID && pick.BaseRef != nil {
			return nil, invalid("select a branch for the default checkout")
		}
		retry[pick.RepositoryID] = true
		before := *member
		applyRetryPick(t, member, pick)
		if member.BaseRef != before.BaseRef || member.BaseSHA != before.BaseSHA ||
			member.Branch != before.Branch || member.AutoBranch != before.AutoBranch {
			changed[pick.RepositoryID] = true
		}
	}
	if t.ID == project.DefaultSpaceID {
		for i, repo := range project.Repos {
			if changed[repo.RepositoryID] {
				project.Repos[i].Branch = findRepo(*t, repo.RepositoryID).Branch
			}
		}
		if err := checkBases(project.Repos); err != nil {
			return nil, err
		}
	}
	return retry, s.checkAbsent(ctx, *project, original, changed)
}

func (s *Service) excludeFailedRepos(ctx context.Context, project store.Project, t *store.TaskSpace, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	exclude := make(map[string]bool, len(ids))
	for _, id := range ids {
		member := findRepo(*t, id)
		if exclude[id] || member == nil || member.Ready {
			return invalid("exclude must select failed members only")
		}
		exclude[id] = true
	}
	if len(exclude) == len(t.Repos) && t.ID != project.DefaultSpaceID {
		return invalid("cannot exclude every repository")
	}
	if err := s.checkAbsent(ctx, project, *t, exclude); err != nil {
		return err
	}
	t.Repos = slices.DeleteFunc(t.Repos, func(r api.Repo) bool { return exclude[r.RepositoryID] })
	t.Ready = len(t.Repos) == 0 || complete(t)
	return nil
}

func applyRetryPick(space *store.TaskSpace, member *api.Repo, pick api.RetryPick) {
	// Omitting a field keeps the server selection. Clearing the branch
	// explicitly restores remote HEAD or a generated child branch.
	if pick.Branch != nil {
		member.Branch = strings.TrimSpace(*pick.Branch)
		member.AutoBranch = member.Branch == "" && space.RequestID != store.DefaultRequest
		if member.AutoBranch {
			member.Branch = branchName(space.Name)
		}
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
func (s *Service) checkAbsent(ctx context.Context, project store.Project, t store.TaskSpace, selected map[string]bool) error {
	var checks []worktree.CheckoutInput
	for _, member := range t.Repos {
		if !selected[member.RepositoryID] {
			continue
		}
		if t.ID == project.DefaultSpaceID && member.Error == checkoutUnavailable {
			continue // No clone was attempted without a guest.
		}
		switch member.Error {
		case "", checkoutUnavailable, checkoutFailed, checkoutUnsafeDirectory:
			tree, err := treeOf(project, t, member)
			if err != nil {
				return err
			}
			checks = append(checks, worktree.CheckoutInput{Tree: tree, AutoBranch: member.AutoBranch, BaseRef: member.BaseRef})
		}
	}
	if len(checks) == 0 {
		return nil
	}
	sb, release, err := s.open(ctx, project)
	if err != nil {
		return err
	}
	defer release()
	for _, check := range checks {
		receipt, err := sb.CheckoutReceipt(ctx, check)
		if err != nil || receipt.Error != "" || receipt.Confirmed(check.Tree) {
			return conflict("checkout may already exist. Retry the original checkout before changing the selection")
		}
	}
	return nil
}

func unavailable() error {
	return apperr.New(http.StatusServiceUnavailable, apperr.APIServiceUnavailable, "workspace service unavailable", nil)
}

func (s *Service) open(ctx context.Context, project store.Project) (worktree.Client, func(), error) {
	if s.acquire == nil {
		return nil, nil, unavailable()
	}
	repos, err := s.initialRepos(ctx, project)
	if err != nil {
		return nil, nil, err
	}
	sb, release, err := s.acquire(ctx, project.Owner, project.ID, repos)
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

func (s *Service) prepare(ctx context.Context, project store.Project, parent store.TaskSpace, t *store.TaskSpace, retry map[string]bool) (api.Space, error) {
	sb, release, err := s.open(ctx, project)
	if err != nil {
		// A previous attempt might have reached Git. Preserve its status
		// across a subsequent offline retry so a lost reply stays fenced.
		if t.ID != project.DefaultSpaceID || t.Revision == 0 {
			markPending(t, retry, checkoutUnavailable)
		}
		t.Ready = complete(t)
		if err := s.store.SaveProgress(ctx, t); err != nil {
			return api.Space{}, err
		}
		return s.setupView(ctx, *t)
	}
	defer release()
	if t.ID == project.DefaultSpaceID && t.Revision != 0 {
		// Clear confirmed failures before Git can create any directory.
		// A crash or an unrecorded response now requires a receipt check.
		markPending(t, retry, "")
		if err := s.store.SaveProgress(ctx, t); err != nil {
			return api.Space{}, err
		}
	}
	if len(t.Repos) == 0 {
		err := s.store.Checkout(ctx, t, "", func(ctx context.Context, _ store.CheckoutBinding) {
			result, err := sb.PrepareWorktree(ctx, worktree.CheckoutInput{Tree: worktree.Tree{SpaceID: t.ID, Isolated: t.Kind == workspaceapi.WorkspaceIsolated}, VerifyOnly: parent.DeletedAt.Valid || parent.RemovalID != ""})
			t.Ready = err == nil && result.Error == ""
		})
		return spaceView(*t), err
	}

	// The project mutation keeps setup workers from claiming their jobs
	// during checkout. Keep the new jobs queued until the batch finishes.
	var queued []*api.Setup
	for i := range t.Repos {
		r := &t.Repos[i]
		if r.Ready || len(retry) > 0 && !retry[r.RepositoryID] {
			continue
		}
		var reconcile bool
		err := s.store.Checkout(ctx, t, r.RepositoryID, func(ctx context.Context, binding store.CheckoutBinding) {
			reconcile = s.prepareMember(ctx, project, parent, t, r, sb, binding)
			refreshQueuedSetups(queued)
			t.Ready = complete(t)
		})
		// A successful checkout atomically replaces the in-flight binding with
		// a ready one. On failure recompute after releasing the reservation.
		if reconcile && (err != nil || !r.Ready) {
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 6*time.Minute)
			_, restoreErr := s.publishGitCatalog(cleanup, project, sb, store.CheckoutBinding{})
			cancel()
			err = errors.Join(err, restoreErr)
		}
		if err != nil {
			return api.Space{}, err
		}
		if r.Setup != nil && r.Setup.State == api.SetupQueued {
			queued = append(queued, r.Setup)
		}

	}
	s.launchSetups(project, *t)
	return s.setupView(ctx, *t)
}

// The checkout reservation covers credential installation as well as Git.
// A stale retry must not install credentials for an excluded repository.
func (s *Service) prepareMember(ctx context.Context, project store.Project, parent store.TaskSpace, t *store.TaskSpace, r *api.Repo, sb worktree.Checkout, binding store.CheckoutBinding) bool {
	input, err := s.checkout(project, parent, *t, *r)
	// A removed origin may still identify an already published checkout.
	// Never recreate a missing checkout from a different source.
	input.VerifyOnly = parent.DeletedAt.Valid || parent.RemovalID != ""
	var update catalogUpdate
	if err == nil && input.NewRepo {
		update, err = s.publishGitCatalog(ctx, project, sb, binding)
		input.AllowClone = update.allowClone && !input.VerifyOnly
	}
	var result worktree.CheckoutResult
	if err == nil {
		result, err = sb.PrepareWorktree(ctx, input)
	}
	if err != nil {
		r.Error = checkoutUnavailable
		if t.ID == project.DefaultSpaceID {
			r.Error = checkoutFailed
		}
		return update.reconcile
	}
	applyCheckoutResult(r, input.Tree, result)
	if r.Ready && t.ID != project.DefaultSpaceID {
		s.planSetup(ctx, project, t, r, sb)
	}
	return update.reconcile
}

func applyCheckoutResult(r *api.Repo, tree worktree.Tree, result worktree.CheckoutResult) {
	r.Error = result.Error
	if result.BaseSHA != "" {
		r.BaseSHA = result.BaseSHA
	}
	r.SkippedFiles = result.Skipped
	r.SkippedTruncated = result.Truncated
	r.SkippedChanges = len(result.Skipped) > 0
	r.Ready = result.Confirmed(tree)
	if !r.Ready && r.Error == "" {
		r.Error = checkoutFailed
	}
	if r.Ready && result.Branch != "" {
		r.Branch = result.Branch
	}
}

func markPending(t *store.TaskSpace, retry map[string]bool, reason string) {
	for i := range t.Repos {
		if !t.Repos[i].Ready && (len(retry) == 0 || retry[t.Repos[i].RepositoryID]) {
			t.Repos[i].Error = reason
		}
	}
}

func (s *Service) checkout(project store.Project, parent, t store.TaskSpace, member api.Repo) (worktree.CheckoutInput, error) {
	tree, err := treeOf(project, t, member)
	if err != nil {
		return worktree.CheckoutInput{}, err
	}
	repository, err := s.repositories.Get(member.RepositoryID)
	if err != nil {
		return worktree.CheckoutInput{}, err
	}
	if repository.RepoURL != tree.URL {
		return worktree.CheckoutInput{}, conflict("repository location changed")
	}
	// A task selects repositories, never the files or HEAD of another chat.
	tree.Isolated = t.Kind == workspaceapi.WorkspaceIsolated
	base, _ := baseOf(project, member.RepositoryID)
	input := worktree.CheckoutInput{Tree: tree, BaseRef: member.BaseRef, AutoBranch: member.AutoBranch, SourceBranch: base.Branch}
	if origin := findRepo(parent, member.RepositoryID); origin != nil && origin.Ready {
		if parent.ID == project.DefaultSpaceID && origin.Branch != "" {
			input.SourceBranch = origin.Branch
		}
		return input, nil
	}
	input.NewRepo = true
	input.CommitName, input.CommitEmail = repository.CommitName, repository.CommitEmail
	return input, nil
}

func (s *Service) checkoutSource(ctx context.Context, project store.Project, t store.TaskSpace) (store.TaskSpace, error) {
	if t.SourceSpaceID == "" {
		return s.space(ctx, project, t.SourceSpaceID)
	}
	source, err := s.store.CheckoutOrigin(ctx, project.ID, t.SourceSpaceID)
	return source, lookupError(err)
}
