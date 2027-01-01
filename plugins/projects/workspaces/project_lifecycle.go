package projects

import (
	"context"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/projectstate"
	workspaceapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/workspace"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/internal/store"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

func (s *Service) SetLifecycle(probe func(context.Context, string, string, projectstate.LifecycleAction) (projectstate.ResourceImpact, error), apply func(context.Context, string, string, projectstate.LifecycleAction) error, clear func(context.Context, string, []string, bool) error) {
	s.lifecycleProbe = probe
	s.lifecycleApply = apply
	s.clearPreviews = clear
}

func (s *Service) ProjectActive(ctx context.Context, user, id string) bool {
	// A reservation must hold the project lock through its own insert or retry.
	if database.InTransaction(ctx) {
		return s.store.LockActiveProject(ctx, user, id) == nil
	}
	_, err := s.project(ctx, user, id)
	return err == nil
}

func (s *Service) Archives(ctx context.Context, user string) ([]projectstate.LifecycleView, error) {
	rows, err := s.store.Archives(ctx, user)
	out := make([]projectstate.LifecycleView, 0, len(rows))
	for _, row := range rows {
		out = append(out, lifecycleView(row))
	}
	return out, err
}

func lifecycleView(row store.ProjectLifecycle) projectstate.LifecycleView {
	v := projectstate.LifecycleView{ID: row.ProjectID, Name: row.Name, Action: row.Action, Operation: row.Operation,
		Pending: row.Pending, Failed: row.Failed, Complete: !row.Pending, Blockers: []string{}}
	if row.Action == projectstate.DiscardProject {
		v.Action, v.Direct = projectstate.DeleteProject, true
	}
	return v
}

func validAction(row store.ProjectLifecycle, in projectstate.LifecycleRequest) bool {
	if row.Deleted {
		return false
	}
	if row.Pending {
		return in.Resume == row.Operation && in.Action == lifecycleView(row).Action && in.Direct == (row.Action == projectstate.DiscardProject)
	}
	if in.Resume != "" {
		return false
	}
	switch in.Action {
	case projectstate.RestoreProject:
		return row.Blocked
	case projectstate.ArchiveProject, projectstate.DeleteProject:
		return !row.Blocked
	default:
		return false
	}
}

type lifecyclePlan struct {
	view      projectstate.LifecycleView
	project   store.Project
	selection api.RemovalScope
	sessions  []string
	scope     string
	resources projectstate.ResourceImpact
}

func (plan *lifecyclePlan) risk(reason string) {
	v := &plan.view
	if v.Action.IsDeletion() {
		v.Warnings = append(v.Warnings, reason)
	} else {
		v.Blockers = append(v.Blockers, reason)
	}
}

func busyTree(sp store.TaskSpace, now time.Time) bool {
	if sp.RemovalID != "" || sp.CheckoutUntil > now.Unix() || len(sp.QueuedScripts) > 0 {
		return true
	}
	for _, r := range sp.Repos {
		if r.Setup != nil && (r.Setup.State == api.SetupRunning || r.Setup.State == api.SetupQueued) {
			return true
		}
	}
	return false
}

// Include retired workspaces since their retained history belongs to the
// project. Only the owner's sessions may enter the cleanup batch.
func (s *Service) loadProjectScope(ctx context.Context, plan *lifecyclePlan) ([]store.TaskSpace, error) {
	p := plan.project
	rows, err := s.store.AllSpaces(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 && !plan.view.Action.IsDeletion() {
		return nil, conflict("missing project workspace")
	}
	plan.selection = api.RemovalScope{WholeProject: plan.view.Action.IsDeletion()}
	for _, row := range rows {
		plan.selection.SpaceIDs = append(plan.selection.SpaceIDs, row.ID)
	}
	sessions, err := s.sessions.PreviewWorkspaceSessions(ctx, p.Owner, p.ID, plan.selection)
	if err != nil {
		return nil, err
	}
	plan.sessions = make([]string, 0, len(sessions))
	for _, session := range sessions {
		plan.sessions = append(plan.sessions, session.ID)
	}
	if !plan.view.Action.IsDeletion() {
		plan.scope = digest([]any{rows, sessions, plan.view.Members})
	}
	return rows, nil
}

func (s *Service) projectPlan(ctx context.Context, p store.Project, action projectstate.LifecycleAction, now time.Time) (lifecyclePlan, error) {
	plan := lifecyclePlan{project: p, view: projectstate.LifecycleView{
		ID: p.ID, Name: p.Name, Action: action, Repositories: len(p.Repos), Blockers: []string{},
	}}
	v := &plan.view
	var err error
	v.Members, err = s.store.MemberCount(ctx, p.ID)
	if err != nil {
		return plan, err
	}
	privacy, ok := s.sessions.(interface {
		OtherProjectSessions(context.Context, string, string) (int, error)
	})
	if !ok {
		return plan, unavailable()
	}
	v.OtherSessions, err = privacy.OtherProjectSessions(ctx, p.Owner, p.ID)
	if err != nil {
		return plan, err
	}
	if v.OtherSessions > 0 {
		plan.risk("team")
	}
	rows, err := s.loadProjectScope(ctx, &plan)
	if err != nil {
		return plan, err
	}
	for _, row := range rows {
		if !row.DeletedAt.Valid {
			v.Spaces++
			if row.Kind == workspaceapi.WorkspaceIsolated {
				v.IsolatedSpaces++
			}
			if busyTree(row, now) {
				v.BusySpaces++
			}
		}
	}
	if v.BusySpaces > 0 || p.GitCatalogUntil > now.UnixMilli() {
		plan.risk("workspace")
	}
	v.Sessions = len(plan.sessions)
	if err = s.sessions.CheckWorkspaceSessions(ctx, p.Owner, p.ID, plan.selection); err != nil {
		plan.risk("sessions")
	}
	return plan, nil
}

func (s *Service) inspectLifecycle(ctx context.Context, p store.Project, previous store.ProjectLifecycle, in projectstate.LifecycleRequest, now time.Time) (lifecyclePlan, error) {
	var plan lifecyclePlan
	if s.sessions == nil || s.lifecycleApply == nil || s.clearPreviews == nil {
		return plan, unavailable()
	}
	expires := now.Add(5 * time.Minute).UnixMilli()
	if in.Confirmation != "" {
		if in.Expires <= now.UnixMilli() || in.Expires > expires {
			return plan, conflict("confirmation expired")
		}
		expires = in.Expires
	}
	// A deletion authorizes the entire named project. Do not require a
	// second successful inspection to confirm or retry cleanup.
	if in.Action.IsDeletion() && (in.Confirmation != "" || in.Resume != "") {
		plan.project = p
		plan.view = projectstate.LifecycleView{Action: in.Action, Expires: expires, Direct: in.Direct}
		plan.view.Confirmation = deletionConfirmation(p, previous.Operation, in.Cascade, in.Direct, expires)
		return plan, nil
	}
	plan, err := s.projectPlan(ctx, p, in.Action, now)
	if err != nil {
		return plan, err
	}
	v := &plan.view
	v.Expires = expires
	if in.Action == projectstate.RestoreProject {
		rows, err := s.store.Spaces(ctx, []string{p.ID})
		if err != nil {
			return plan, err
		}
		if _, err = s.gitCredentials(p, installed(rows), ""); err != nil {
			v.Blockers = append(v.Blockers, "credentials")
		}
	}
	if err := s.inspectResources(ctx, &plan, previous.HadGuest); err != nil {
		return plan, err
	}
	resources := plan.resources
	if in.Action.IsDeletion() {
		if in.Direct {
			return plan, conflict("direct deletion requires a current confirmation")
		}
		if resources.Allocated && !resources.Running && len(p.Repos) > 0 {
			v.Warnings = append(v.Warnings, "checkout")
		}
		v.Confirmation = deletionConfirmation(p, previous.Operation, in.Cascade, false, expires)
		if in.Cascade && resources.Allocated && !resources.Running {
			v.DirectConfirmation = deletionConfirmation(p, previous.Operation, true, true, expires)
		}
	} else {
		v.Confirmation = digest([]any{p.ID, p.Owner, p.Revision, plan.scope, resources.Stamp, *v})
	}
	return plan, nil
}

func (s *Service) inspectResources(ctx context.Context, plan *lifecyclePlan, hadGuest bool) error {
	p, v := plan.project, &plan.view
	if v.Action.IsDeletion() {
		// An unreachable provider should only cost a bounded wait for a warning.
		probe, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		ctx = probe
	}
	var err error
	if s.lifecycleProbe == nil {
		err = unavailable()
	} else {
		plan.resources, err = s.lifecycleProbe(ctx, p.Owner, p.ID, v.Action)
	}
	if err != nil && !v.Action.IsDeletion() {
		return unavailable()
	}
	resources := plan.resources
	v.Services, v.Points, v.Running = resources.Services, resources.Points, resources.Running
	if resources.Busy {
		plan.risk("runtime")
	}
	if resources.LocalChanges {
		plan.risk("changes")
	}
	if err != nil || resources.Unverified || hadGuest && !resources.Allocated && v.Action != projectstate.ArchiveProject {
		plan.risk("unknown")
	}
	return nil
}

// Bind consent to the project identity and lifecycle, independent of files,
// chat activity, membership and the availability of a guest.
func deletionConfirmation(p store.Project, prior string, cascade, direct bool, expires int64) string {
	return digest([]any{projectstate.DeleteProject, p.ID, p.Owner, p.RequestID, p.Name, prior, cascade, direct, expires})
}

func (s *Service) previousLifecycle(ctx context.Context, user, id string) (store.ProjectLifecycle, error) {
	if user == "" || s.activeAccount != nil && s.activeAccount(ctx, user) != nil {
		return store.ProjectLifecycle{}, lookupError(gorm.ErrRecordNotFound)
	}
	previous, err := s.store.Lifecycle(ctx, user, id)
	if err != nil {
		return store.ProjectLifecycle{}, err
	}
	if previous.Operation != "" && (previous.Owner != user || previous.ProjectID != id) {
		return store.ProjectLifecycle{}, lookupError(gorm.ErrRecordNotFound)
	}
	return previous, nil
}

func (s *Service) checkLifecycleAction(previous store.ProjectLifecycle, in projectstate.LifecycleRequest) error {
	if !validAction(previous, in) {
		return conflict("invalid project transition")
	}
	// A legacy writer does not honor the project fence or deletion tombstone.
	// Do not start a transition. A preview, retry or resume is still safe.
	if s.legacyProjectWriters && !previous.Pending && in.Confirmation != "" {
		return unavailable()
	}
	return nil
}

func (s *Service) Lifecycle(ctx context.Context, user, id, _ string, in projectstate.LifecycleRequest) (result projectstate.LifecycleView, err error) {
	// Only a server-issued operation ID may be associated with a failure.
	var operation string
	defer func() {
		if err != nil {
			s.auditRejection(ctx, user, id, "project.lifecycle", operation)
		}
	}()
	var empty projectstate.LifecycleView
	previous, err := s.previousLifecycle(ctx, user, id)
	if err != nil {
		return empty, err
	}
	if in.Action == projectstate.DiscardProject || in.Cascade && in.Action != projectstate.DeleteProject || in.Direct && !in.Cascade {
		return empty, conflict("invalid deletion options")
	}
	last := lifecycleView(previous)
	if previous.Operation != "" && !previous.Pending && last.Action == in.Action && last.Direct == in.Direct &&
		(in.Confirmation == previous.Confirmation || in.Resume == previous.Operation) {
		return last, nil
	}
	if err := s.checkLifecycleAction(previous, in); err != nil {
		return empty, err
	}
	p, err := s.store.Owned(ctx, user, id)
	if err != nil {
		return empty, lookupError(err)
	}
	if p.Owner != user || p.ID != id {
		return empty, lookupError(gorm.ErrRecordNotFound)
	}
	now, err := s.store.Now(ctx)
	if err != nil {
		return empty, err
	}
	plan, err := s.inspectLifecycle(ctx, p, previous, in, now)
	if err != nil {
		return empty, err
	}
	if in.Resume == "" && in.Confirmation == "" {
		return plan.view, nil
	}
	if len(plan.view.Blockers) > 0 {
		return empty, removalConflict(plan.view.Blockers[0], "project operation blocked")
	}
	if in.Action == projectstate.DeleteProject && in.Name != p.Name {
		return empty, conflict("project operation blocked")
	}
	if in.Resume == "" && plan.view.Confirmation != in.Confirmation {
		return empty, removalConflict("changed", "project scope changed")
	}
	operation = previous.Operation
	if !previous.Pending {
		operation = uuid.NewString()
	}
	return s.applyLifecycle(ctx, plan, previous, operation)
}

func (s *Service) checkLockedPlan(ctx context.Context, plan *lifecyclePlan) error {
	p := plan.project
	if s.activeAccount != nil && s.activeAccount(ctx, p.Owner) != nil {
		return lookupError(gorm.ErrRecordNotFound)
	}
	now, err := s.store.Now(ctx)
	if err != nil {
		return err
	}
	if plan.view.Expires <= now.UnixMilli() {
		return conflict("confirmation expired")
	}
	if plan.view.Action.IsDeletion() {
		// Freeze the latest scope while new work is excluded by the project lock.
		_, err = s.loadProjectScope(ctx, plan)
		return err
	}
	current, err := s.projectPlan(ctx, p, plan.view.Action, now)
	if err != nil {
		return err
	}
	if current.scope != plan.scope || len(current.view.Blockers) > 0 {
		return removalConflict("changed", "project scope changed")
	}
	return nil
}

func (s *Service) applyLifecycle(ctx context.Context, plan lifecyclePlan, previous store.ProjectLifecycle, operation string) (projectstate.LifecycleView, error) {
	p := plan.project
	r := previous
	if !previous.Pending {
		r = store.ProjectLifecycle{ProjectID: p.ID, Owner: p.Owner, Name: p.Name, RequestID: p.RequestID, Operation: operation, Action: plan.view.Action, Confirmation: plan.view.Confirmation}
		if plan.view.Direct {
			r.Action = projectstate.DiscardProject
		}
	}
	r.HadGuest = r.HadGuest || plan.resources.Allocated
	r.Lease = uuid.NewString()
	err := s.store.BeginLifecycle(ctx, p, &r, previous.Operation, func(tx context.Context) error {
		if err := s.checkLockedPlan(tx, &plan); err != nil {
			return err
		}
		step := "start"
		if previous.Pending {
			step = "resume"
		}
		return s.recordAccess(tx, api.AccessEvent{Actor: p.Owner, ProjectID: p.ID, Action: "project.lifecycle." + string(r.Action) + "." + step, Operation: r.Operation})
	})
	if err != nil {
		return projectstate.LifecycleView{}, err
	}
	work, cancel := context.WithTimeout(ctx, 8*time.Minute)
	defer cancel()
	// Revalidate any preservation requirements after fencing admission.
	if probeErr := s.prepareRelease(work, plan); probeErr != nil {
		rollback, done := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer done()
		if err := s.store.CancelLifecycle(rollback, r, previous); err != nil {
			return projectstate.LifecycleView{}, err
		}
		return projectstate.LifecycleView{}, probeErr
	}
	err = s.executeLifecycle(work, plan)
	finish, done := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer done()
	if saveErr := s.store.FinishLifecycle(finish, r, err != nil, func(tx context.Context) error {
		return s.recordAccess(tx, api.AccessEvent{Actor: p.Owner, ProjectID: p.ID, Action: "project.lifecycle." + string(r.Action) + ".finish", Operation: r.Operation, Failed: err != nil})
	}); saveErr != nil {
		return projectstate.LifecycleView{}, saveErr
	}
	r.Pending = err != nil
	r.Failed = err != nil
	if r.Action.IsDeletion() && !r.Pending {
		r.Name = ""
	}
	return lifecycleView(r), nil
}

// Only archive and restore depend on preserving a verified copy.
func (s *Service) prepareRelease(ctx context.Context, plan lifecyclePlan) error {
	if plan.view.Action.IsDeletion() {
		return nil
	}
	p := plan.project
	current, err := s.lifecycleProbe(ctx, p.Owner, p.ID, plan.view.Action)
	if err != nil {
		return unavailable()
	}
	if current != plan.resources {
		if current.Busy {
			return removalConflict("runtime", "project resources changed")
		}
		return removalConflict("changed", "project resources changed")
	}
	return nil
}

func (s *Service) executeLifecycle(ctx context.Context, plan lifecyclePlan) error {
	p := plan.project
	action := plan.view.Action
	if plan.view.Direct {
		action = projectstate.DiscardProject
	}
	var closeErr error
	if action.IsDeletion() {
		// A guest may be unreachable even when the provider can destroy it.
		// Attempt graceful shutdown first, then settle any interrupted closes
		// against the released allocation before retiring history.
		closeErr = s.sessions.CloseWorkspaceSessions(ctx, p.Owner, p.ID, plan.selection, plan.sessions)
	}
	if err := s.lifecycleApply(ctx, p.Owner, p.ID, action); err != nil {
		return err
	}
	if action == projectstate.ArchiveProject {
		return s.clearPreviews(ctx, p.ID, plan.sessions, false)
	}
	if !action.IsDeletion() {
		return nil
	}
	if closeErr != nil {
		if err := s.sessions.CloseWorkspaceSessions(ctx, p.Owner, p.ID, plan.selection, plan.sessions); err != nil {
			return err
		}
	}
	if err := s.clearPreviews(ctx, p.ID, plan.sessions, true); err != nil {
		return err
	}
	return s.sessions.RetireWorkspaceSessions(ctx, p.Owner, p.ID, plan.selection, true)
}
