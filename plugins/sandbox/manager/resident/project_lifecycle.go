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

// Check each local branch against its fetched remote-tracking references.
// Return only the decision. No file, branch or commit names leave the guest.
const verifiedCheckout = "verified"
const projectGitSafety = `import os,subprocess
root="/root/workspace"
def git(path,*args):
    return subprocess.check_output(["git","-C",path,"-c","core.fsmonitor=false",*args],stderr=subprocess.DEVNULL,timeout=6).strip()
for path,dirs,files in os.walk(root,onerror=lambda err: (_ for _ in ()).throw(err)):
    if ".git" in dirs or ".git" in files:
        if git(path,"status","--porcelain","--untracked-files=normal") or git(path,"rev-list","-1","HEAD","--branches","--not","--remotes"):
            raise SystemExit(1)
        if ".git" in dirs: dirs.remove(".git")
print("verified")`

func (s *Service) InspectProject(ctx context.Context, user, id string, action projectstate.LifecycleAction) (projectstate.ResourceImpact, error) {
	var report projectstate.ResourceImpact
	rows, err := s.ProjectServices(ctx, id)
	if err != nil {
		return report, err
	}
	report.Services = len(rows)
	row, err := sandboxrecords.NewRecords(s.db).ProjectResident(ctx, user, id)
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
	report.Busy = s.modelBusy(row) || s.externalInUse(row) || row.WorkspaceLeases.Writer != ""
	if !report.Running {
		if row.RecoveryKind == sandboxstate.SandboxRecoveryKindSnapshot {
			report.Points++
		}
		report.Unverified = s.verifySavedProject(ctx, row) != nil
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
	if err = s.checkGuestActivity(ctx, row.ID, sb, sandboxstate.SandboxRecoveryKindFiles); err != nil {
		report.Busy = true
		return report, nil
	}
	if action == projectstate.DeleteProject {
		out, err := sb.ExecScript(ctx, 20*time.Second, "python3", projectGitSafety)
		report.Unverified = err != nil || strings.TrimSpace(out) != verifiedCheckout
		mark, err := sb.WorkspaceStamp(ctx)
		if err != nil {
			return report, err
		}
		report.Stamp += mark
	}
	return report, nil
}

func (s *Service) ApplyProject(ctx context.Context, user, id string, action projectstate.LifecycleAction) error {
	records := sandboxrecords.NewRecords(s.db)
	row, err := records.ProjectResident(ctx, user, id)
	if err != nil {
		return err
	}
	if row != nil {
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
	if action != projectstate.DeleteProject {
		return nil
	}
	if row != nil {
		if err = s.Destroy(ctx, row.ID); err != nil {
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
