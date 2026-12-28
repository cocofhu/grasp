package projects

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/projectstate"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/internal/store"
)

func (s *Service) SetLifecycle(probe func(context.Context, string, string, projectstate.LifecycleAction) (projectstate.ResourceImpact, error), apply func(context.Context, string, string, projectstate.LifecycleAction) error, clear func(context.Context, string, []string, bool) error) {
	s.lifecycleProbe = probe
	s.lifecycleApply = apply
	s.clearPreviews = clear
}

func (s *Service) ProjectActive(ctx context.Context, user, id string) bool {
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
	return projectstate.LifecycleView{ID: row.ProjectID, Name: row.Name, Action: row.Action, Operation: row.Operation, Pending: row.Pending, Failed: row.Failed, Complete: !row.Pending, Blockers: []string{}}
}

func validAction(row store.ProjectLifecycle, in projectstate.LifecycleRequest) bool {
	if row.Deleted {
		return false
	}
	if row.Pending {
		return in.Resume == row.Operation && in.Action == row.Action
	}
	if in.Resume != "" {
		return false
	}
	switch in.Action {
	case projectstate.RestoreProject:
		return row.Blocked
	case projectstate.ArchiveProject, projectstate.DeleteProject:
		return !row.Blocked
	}
	return false
}

type lifecyclePlan struct {
	view      projectstate.LifecycleView
	project   store.Project
	spaces    []string
	sessions  []string
	scope     string
	resources projectstate.ResourceImpact
}

func busyTree(sp store.TaskSpace, now int64) bool {
	if sp.DeletedAt.Valid {
		return false
	}
	if sp.RemovalID != "" || sp.CheckoutUntil > now || len(sp.QueuedScripts) > 0 {
		return true
	}
	for _, r := range sp.Repos {
		if r.Setup != nil && (r.Setup.State == api.SetupRunning || r.Setup.State == api.SetupQueued) {
			return true
		}
	}
	return false
}

func (s *Service) projectPlan(ctx context.Context, p store.Project, action projectstate.LifecycleAction, now int64) (lifecyclePlan, error) {
	var plan lifecyclePlan
	if s.sessions == nil {
		return plan, unavailable()
	}
	rows, err := s.store.AllSpaces(ctx, p.ID)
	if err != nil {
		return plan, err
	}
	if len(rows) == 0 {
		return plan, conflict("missing project workspace")
	}
	plan.project = p
	v := projectstate.LifecycleView{ID: p.ID, Name: p.Name, Action: action, Repositories: len(p.Repos), Blockers: []string{}}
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
	if v.OtherSessions > 0 || v.Members > 1 && action == projectstate.DeleteProject {
		v.Blockers = append(v.Blockers, "team")
	}
	busy := p.GitCatalogUntil > now
	for _, row := range rows {
		plan.spaces = append(plan.spaces, row.ID)
		if !row.DeletedAt.Valid {
			v.Spaces++
		}
		busy = busy || busyTree(row, now)
	}
	if busy {
		v.Blockers = append(v.Blockers, "workspace")
	}
	sessions, err := s.sessions.PreviewWorkspaceSessions(ctx, p.Owner, p.ID, plan.spaces)
	if err != nil {
		return plan, err
	}
	v.Sessions = len(sessions)
	for _, session := range sessions {
		plan.sessions = append(plan.sessions, session.ID)
	}
	if err = s.sessions.CheckWorkspaceSessions(ctx, p.Owner, p.ID, plan.spaces); err != nil {
		v.Blockers = append(v.Blockers, "sessions")
	}
	plan.scope = digest([]any{rows, sessions, v.Members})
	plan.view = v
	return plan, nil
}

func (s *Service) inspectLifecycle(ctx context.Context, p store.Project, in projectstate.LifecycleRequest, now time.Time) (lifecyclePlan, error) {
	plan, err := s.projectPlan(ctx, p, in.Action, now.UnixMilli())
	if err != nil {
		return plan, err
	}
	if s.lifecycleProbe == nil || s.lifecycleApply == nil || s.clearPreviews == nil {
		return plan, unavailable()
	}
	v := &plan.view
	if in.Action == projectstate.RestoreProject {
		rows, err := s.store.Spaces(ctx, []string{p.ID})
		if err != nil {
			return plan, err
		}
		if _, err = s.gitCredentials(p, installed(rows), ""); err != nil {
			v.Blockers = append(v.Blockers, "credentials")
		}
	}
	resources, err := s.lifecycleProbe(ctx, p.Owner, p.ID, in.Action)
	if err != nil {
		return plan, unavailable()
	}
	plan.resources = resources
	v.Services = resources.Services
	v.Points = resources.Points
	v.Running = resources.Running
	if resources.Busy {
		v.Blockers = append(v.Blockers, "runtime")
	}
	if resources.Unverified {
		v.Blockers = append(v.Blockers, "unknown")
	}
	if in.Action == projectstate.DeleteProject && len(p.Repos) > 0 && resources.Allocated && !resources.Running && in.Resume == "" {
		v.Blockers = append(v.Blockers, "checkout")
	}
	v.Expires = now.Add(5 * time.Minute).UnixMilli()
	if in.Confirmation != "" {
		if in.Expires <= now.UnixMilli() || in.Expires > v.Expires {
			return plan, conflict("confirmation expired")
		}
		v.Expires = in.Expires
	}
	v.Confirmation = digest([]any{p.ID, p.Owner, p.Revision, plan.scope, resources.Stamp, *v})
	return plan, nil
}

func (s *Service) Lifecycle(ctx context.Context, user, id, _ string, in projectstate.LifecycleRequest) (projectstate.LifecycleView, error) {
	var empty projectstate.LifecycleView
	previous, err := s.store.Lifecycle(ctx, user, id)
	if err != nil {
		return empty, err
	}
	if previous.Operation != "" && !previous.Pending && previous.Action == in.Action &&
		(in.Confirmation == previous.Confirmation || in.Resume == previous.Operation) {
		return lifecycleView(previous), nil
	}
	if !validAction(previous, in) {
		return empty, conflict("invalid project transition")
	}
	p, err := s.store.Owned(ctx, user, id)
	if err != nil {
		return empty, lookupError(err)
	}
	now, err := s.store.Now(ctx)
	if err != nil {
		return empty, err
	}
	plan, err := s.inspectLifecycle(ctx, p, in, now)
	if err != nil {
		return empty, err
	}
	// A missing resident is expected before the first checkout. Once a
	// previous operation recorded a guest, require its recovery evidence
	// unless resuming the cleanup that already released it.
	if previous.HadGuest && !plan.resources.Allocated && (in.Action == projectstate.RestoreProject || in.Action == projectstate.DeleteProject && in.Resume == "") {
		plan.view.Blockers = append(plan.view.Blockers, "unknown")
	}
	if in.Resume == "" && in.Confirmation == "" {
		return plan.view, nil
	}
	if len(plan.view.Blockers) > 0 || in.Action == projectstate.DeleteProject && in.Name != p.Name {
		return empty, conflict("project operation blocked")
	}
	if in.Resume == "" && plan.view.Confirmation != in.Confirmation {
		return empty, conflict("project scope changed")
	}
	return s.applyLifecycle(ctx, plan, previous)
}

func (s *Service) applyLifecycle(ctx context.Context, plan lifecyclePlan, previous store.ProjectLifecycle) (projectstate.LifecycleView, error) {
	p := plan.project
	r := previous
	if !previous.Pending {
		r = store.ProjectLifecycle{ProjectID: p.ID, Owner: p.Owner, Name: p.Name, RequestID: p.RequestID, Operation: uuid.NewString(), Action: plan.view.Action, Confirmation: plan.view.Confirmation}
	}
	r.HadGuest = r.HadGuest || plan.resources.Allocated
	r.Lease = uuid.NewString()
	err := s.store.BeginLifecycle(ctx, p, &r, previous.Operation, func(tx context.Context) error {
		now, err := s.store.Now(tx)
		if err != nil {
			return err
		}
		current, err := s.projectPlan(tx, p, r.Action, now.UnixMilli())
		if err != nil {
			return err
		}
		if current.scope != plan.scope || len(current.view.Blockers) > 0 || plan.view.Expires <= now.UnixMilli() {
			return conflict("project scope changed")
		}
		return nil
	})
	if err != nil {
		return projectstate.LifecycleView{}, err
	}
	work, cancel := context.WithTimeout(ctx, 8*time.Minute)
	defer cancel()
	// The first probe was outside the SQL transaction. Check its result again
	// once admission is fenced, before releasing any guest or deleting data.
	current, probeErr := s.lifecycleProbe(work, p.Owner, p.ID, r.Action)
	if probeErr != nil || current != plan.resources {
		rollback, done := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer done()
		if err := s.store.CancelLifecycle(rollback, r, previous); err != nil {
			return projectstate.LifecycleView{}, err
		}
		if probeErr != nil {
			return projectstate.LifecycleView{}, unavailable()
		}
		return projectstate.LifecycleView{}, conflict("project resources changed")
	}
	err = s.executeLifecycle(work, plan)
	finish, done := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer done()
	if saveErr := s.store.FinishLifecycle(finish, r, err != nil); saveErr != nil {
		return projectstate.LifecycleView{}, saveErr
	}
	r.Pending = err != nil
	r.Failed = err != nil
	if r.Action == projectstate.DeleteProject && !r.Pending {
		r.Name = ""
	}
	return lifecycleView(r), nil
}

func (s *Service) executeLifecycle(ctx context.Context, plan lifecyclePlan) error {
	p := plan.project
	action := plan.view.Action
	if err := s.lifecycleApply(ctx, p.Owner, p.ID, action); err != nil {
		return err
	}
	if action == projectstate.ArchiveProject {
		return s.clearPreviews(ctx, p.ID, plan.sessions, false)
	}
	if action != projectstate.DeleteProject {
		return nil
	}
	if err := s.clearPreviews(ctx, p.ID, plan.sessions, true); err != nil {
		return err
	}
	return s.sessions.RetireWorkspaceSessions(ctx, p.Owner, p.ID, plan.spaces, true)
}
