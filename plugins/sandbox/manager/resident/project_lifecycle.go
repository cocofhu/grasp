package resident

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/projectstate"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

func (s *Service) SetProjectActive(active func(context.Context, string, string) bool) {
	s.projectActive = active
}

func (s *Service) blockedProject(ctx context.Context, user, id string) bool {
	return id != "" && s.projectActive != nil && !s.projectActive(ctx, user, id)
}

func (s *Service) verifySavedProject(ctx context.Context, row *sandboxrecord.Resident) error {
	if row.Status != sandboxstate.SandboxStatusStopped || row.CleanupPending {
		return sandboxapi.ErrWorkspaceBusy
	}
	if row.RecoveryKind == sandboxstate.SandboxRecoveryKindSnapshot {
		if s.mgr == nil || s.mgr.Gateway() == nil {
			return errSandboxNotReady
		}
		guest, err := s.mgr.Gateway().Inspect(ctx, row.Name)
		if err != nil || guest.Status != sandboxstate.SandboxGatewayStopped {
			return errSandboxNotReady
		}
		return nil
	}
	point, ok := row.LatestRecoveryPoint()
	if !ok || row.RecoveryKind != sandboxstate.SandboxRecoveryKindFiles {
		return errSandboxNotReady
	}
	return s.verifyRecoveryPoint(ctx, point)
}

// A failed resume can leave a live guest even when the record says
// stopped. Report any activity without starting it or reading its files.
func (s *Service) inspectStoppedGuest(ctx context.Context, row *sandboxrecord.Resident) (bool, error) {
	if s.mgr == nil || strings.TrimSpace(row.Name) == "" {
		return false, errSandboxNotReady
	}
	status, err := s.mgr.ProbeStatus(ctx, row.Name)
	if err != nil {
		return false, err
	}
	if workloadReleasedStatus(status) {
		return false, nil
	}
	if status != string(sandboxstate.SandboxObservationRunning) {
		return false, errSandboxNotReady
	}
	sb, err := s.mgr.Attach(ctx, row.Name)
	if err != nil {
		return false, err
	}
	activity, err := sb.ProbeActivity(ctx)
	return activity.Model || activity.Interaction || activity.Background, err
}

const (
	verifiedCheckout = "verified"
	changedCheckout  = "changes"
)

// Check each local branch against its fetched remote-tracking references.
// Return only the decision. No file, branch or commit names leave the guest.
const projectGitSafety = `import os,subprocess
root="/root/workspace"
def git(path,*args):
    # A status refresh can rewrite a linked worktree index even during a preview.
    cmd = ["git","--no-optional-locks","-C",path,"-c","core.fsmonitor=false",*args]
    return subprocess.check_output(cmd,stderr=subprocess.DEVNULL,timeout=6).strip()
for path,dirs,files in os.walk(root,onerror=lambda err: (_ for _ in ()).throw(err)):
    if ".git" in dirs or ".git" in files:
        if git(path,"status","--porcelain","--untracked-files=normal") or git(path,"rev-list","-1","HEAD","--branches","--not","--remotes"):
            print("changes")
            raise SystemExit(0)
        if ".git" in dirs: dirs.remove(".git")
print("verified")`

func (s *Service) residentForInspection(ctx context.Context, user, id string, action projectstate.LifecycleAction) (*sandboxrecord.Resident, error) {
	records := sandboxrecords.NewRecords(s.db)
	row, err := records.ProjectResident(ctx, user, id)
	if err != nil || row == nil {
		return row, err
	}
	// A failed restore can leave expired leases on the stored row. Read
	// live leases against the database clock when reporting activity.
	leases := row.WorkspaceLeases
	if action == projectstate.DeleteProject && (leases.Writer != "" || len(leases.Users)+len(leases.External) > 0) {
		row, err = records.GetOwned(ctx, row.ID, user)
		if err != nil || !row.MatchesProject(id, user) {
			return nil, errSandboxNotReady
		}
	}
	return row, nil
}

func (s *Service) InspectProject(ctx context.Context, user, id string, action projectstate.LifecycleAction) (projectstate.ResourceImpact, error) {
	var report projectstate.ResourceImpact
	rows, err := s.ProjectServices(ctx, id)
	if err != nil {
		return report, err
	}
	report.Services = len(rows)
	row, err := s.residentForInspection(ctx, user, id, action)
	if err != nil {
		return report, err
	}
	if row == nil {
		stamp, _ := json.Marshal(rows)
		report.Stamp = string(stamp)
		return report, nil
	}
	stamp, _ := json.Marshal([]any{rows, row.ID, row.Name, row.Status, row.RecoveryKind, row.RecoveryPoints})
	report.Stamp = string(stamp)
	report.Allocated = true
	report.Points = len(row.RecoveryPoints)
	report.Running = row.Status == sandboxstate.SandboxStatusRunning
	otherBusy := s.projectInUse(row.ID) || s.externalInUse(row) || row.WorkspaceLeases.Writer != "" ||
		action == projectstate.DeleteProject && len(row.WorkspaceLeases.Users) > 0
	report.Busy = otherBusy || s.chatsBusy(row.ID)
	if !report.Running {
		if row.RecoveryKind == sandboxstate.SandboxRecoveryKindSnapshot {
			report.Points++
		}
		report.Unverified = s.verifySavedProject(ctx, row) != nil
		if action.IsDeletion() && !otherBusy {
			busy, err := s.inspectStoppedGuest(ctx, row)
			report.Busy = report.Busy || busy
			report.Unverified = report.Unverified || err != nil
		}
		return report, nil
	}
	if action == projectstate.RestoreProject || s.mgr == nil || !canAttachProject(row) {
		report.Unverified = true
		return report, nil
	}
	sb, err := s.mgr.Attach(ctx, row.Name)
	if err != nil {
		return report, err
	}
	if action.IsDeletion() {
		activity, activityErr := sb.ProbeActivity(ctx)
		report.Busy = report.Busy || activity.Model || activity.Interaction || activity.Background
		out, err := sb.ExecScript(ctx, 20*time.Second, "python3", projectGitSafety)
		result := strings.TrimSpace(out)
		report.LocalChanges = err == nil && result == changedCheckout
		report.Unverified = activityErr != nil || err != nil || !report.LocalChanges && result != verifiedCheckout
		return report, nil
	}
	model, err := s.inspectGuestActivity(ctx, row.ID, sb, sandboxstate.SandboxRecoveryKindFiles)
	report.Busy = report.Busy || model || err != nil
	return report, nil
}

func (s *Service) ApplyProject(ctx context.Context, user, id string, action projectstate.LifecycleAction) error {
	records := sandboxrecords.NewRecords(s.db)
	row, err := records.ProjectResident(ctx, user, id)
	if err != nil {
		return err
	}
	if row != nil && !action.IsDeletion() {
		if action != projectstate.RestoreProject && row.Status != sandboxstate.SandboxStatusStopped {
			if err = s.reclaimObserved(ctx, row, true); err != nil {
				return err
			}
			row, err = records.ProjectResident(ctx, user, id)
			if err != nil || row == nil {
				return errors.New("missing project after release")
			}
		}
		if err = s.verifySavedProject(ctx, row); err != nil {
			return err
		}
	}
	if !action.IsDeletion() {
		return nil
	}
	if row != nil {
		if !row.MatchesProject(id, user) || s.mgr == nil {
			return errSandboxNotReady
		}
		if err = s.removeResident(ctx, row.ID, row); err != nil {
			return err
		}
		if left, err := records.ProjectResident(ctx, user, id); err != nil || left != nil {
			return errors.New("project cleanup incomplete")
		}
	}
	if err = s.metrics.Forget(ctx, id); err != nil {
		return err
	}
	return sandboxrecords.NewServices(s.db).RemoveProjectData(ctx, id)
}
