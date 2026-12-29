package resident

import (
	"context"
	"path/filepath"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/cocofhu/grasp/link"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

func (s *Service) ProjectServices(ctx context.Context, id string) ([]sandboxapi.ProjectService, error) {
	rows, err := sandboxrecords.NewServices(s.db).List(ctx, id)
	out := make([]sandboxapi.ProjectService, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.ProjectService)
	}
	return out, err
}

func (s *Service) CheckServiceDependencies(ctx context.Context, id string, spaces []string) error {
	rows, err := s.ProjectServices(ctx, id)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if slices.Contains(spaces, r.SpaceID) {
			return sandboxrecords.ErrServiceChanged
		}
	}
	return nil
}

func validDefinition(d sandboxapi.ProjectService) bool {
	return (d.EnvironmentRef == "" || d.EnvironmentRef == sandboxapi.SandboxModeEnvironment) &&
		strings.TrimSpace(d.Name) != "" && len(d.Name) <= 100 && strings.TrimSpace(d.Command) != "" && len(d.Command) <= 2048 &&
		filepath.IsLocal(d.Directory) && len(d.Directory) <= 256 && len(d.HealthPath) <= 256 &&
		(d.Port == 0 && d.HealthPath == "" || d.Port > 0 && d.Port <= 65535 && (link.Target{Service: link.Application, Port: uint16(d.Port)}).Valid() && (d.HealthPath == "" || strings.HasPrefix(d.HealthPath, "/")))
}

func prepareServiceDefinition(d *sandboxapi.ProjectService, count int, resolve func(string, string) (string, error)) error {
	if !validDefinition(*d) || d.ID == "" && count >= 40 {
		return sandboxrecords.ErrServiceChanged
	}
	if _, err := resolve(d.SpaceID, d.RepositoryID); err != nil {
		return err
	}
	if d.ID == "" {
		d.ID = uuid.NewString()
	}
	return nil
}

func validateServiceRequest(user string, in sandboxapi.ServiceInput, row sandboxrecords.ServiceRecord) error {
	// Only the persisted definition grants access. A newly shared edit
	// must never publish logs produced by the previous private definition.
	if in.Actor != user && (!row.Shared || in.Action == sandboxapi.ServiceLogs && row.RunVersion != row.Revision) {
		return sandboxapi.ErrServiceNotShared
	}
	if in.LogRunID != "" && in.Action != sandboxapi.ServiceLogs {
		return sandboxrecords.ErrServiceChanged
	}
	if row.ID != in.Service.ID || row.Revision != in.Service.Revision || row.RunID != in.Service.RunID || row.ID == "" && in.Action != sandboxapi.ServiceSave {
		return sandboxrecords.ErrServiceChanged
	}
	return nil
}

func (s *Service) allowServiceAction(ctx context.Context, user, id string, in sandboxapi.ServiceInput) bool {
	// Legacy workspace removal does not check service dependencies.
	if s.legacyProjectWriters && (in.Action == sandboxapi.ServiceSave || in.Action == sandboxapi.ServiceStart) {
		return false
	}
	if s.blockedProject(ctx, user, id) {
		return false
	}
	return in.Actor == user || (in.Action != sandboxapi.ServiceSave && in.Action != sandboxapi.ServiceRemove)
}

func (s *Service) ProjectService(ctx context.Context, user, id string, in sandboxapi.ServiceInput, resolve func(string, string) (string, error)) (sandboxapi.ServiceReply, error) {
	var reply sandboxapi.ServiceReply
	invalid := sandboxrecords.ErrServiceChanged
	if in.Actor == "" {
		in.Actor = user
	}
	if !s.allowServiceAction(ctx, user, id, in) {
		return reply, invalid
	}
	store := sandboxrecords.NewServices(s.db)
	list, err := store.List(ctx, id)
	if err != nil {
		return reply, err
	}
	row := findService(list, in.Service.ID)
	if err := validateServiceRequest(user, in, row); err != nil {
		return reply, err
	}
	save := in.Action == sandboxapi.ServiceSave
	if save {
		if err := prepareServiceDefinition(&in.Service, len(list), resolve); err != nil {
			return reply, err
		}
		in.Service.RunVersion = row.RunVersion
	}
	reply.Service = row.ProjectService

	if row.RunID != "" || in.Action == sandboxapi.ServiceStart || in.Action == sandboxapi.ServiceStatus {
		reply, err = s.runServiceAction(ctx, user, id, in, resolve, row)
		if err != nil || reply.Unknown {
			return reply, err
		}
	}

	switch in.Action {
	case sandboxapi.ServiceSave, sandboxapi.ServiceRemove:
		if reply.Running || s.blockedProject(ctx, user, id) {
			return reply, invalid
		}
		if save {
			row.ProjectService = in.Service
			if !reply.Available {
				row.RunID, row.RunVersion, row.Epoch, row.Allocation = "", 0, "", ""
			}
		}
		if err := store.Save(ctx, user, id, &row, !save); err != nil {
			return reply, err
		}
		reply.Service = row.ProjectService
	case sandboxapi.ServiceStop, sandboxapi.ServiceLogs:
		if row.RunID == "" {
			return reply, invalid
		}
	case sandboxapi.ServiceStart, sandboxapi.ServiceStatus:
		// These actions were handled by runServiceAction.
	default:
		return reply, invalid
	}
	return reply, nil
}

func (s *Service) runServiceAction(ctx context.Context, user, id string, in sandboxapi.ServiceInput, resolve func(string, string) (string, error), row sandboxrecords.ServiceRecord) (sandboxapi.ServiceReply, error) {
	reply := sandboxapi.ServiceReply{Service: row.ProjectService}
	invalid := sandboxrecords.ErrServiceChanged
	guest, err := sandboxrecords.NewRecords(s.db).ProjectResident(ctx, user, id)
	if err != nil {
		return reply, err
	}
	// A missing or fully stopped guest cannot still be executing the command.
	// Transitions, incomplete cleanup and a missing live manager are uncertain.
	if guest == nil || (guest.Status == sandboxstate.SandboxStatusStopped && !guest.CleanupPending &&
		guest.StartState == sandboxstate.SandboxStartNormal && guest.RecoveryPhase == sandboxstate.SandboxRecoveryPhaseUnset) {
		switch in.Action {
		case sandboxapi.ServiceStatus, sandboxapi.ServiceSave, sandboxapi.ServiceRemove:
			return reply, nil
		default:
			return reply, invalid
		}
	}
	if !canAttachProject(guest) || s.mgr == nil {
		reply.Unknown = true
		return reply, nil
	}
	name := guest.Name
	use, err := s.acquireProjectReader(ctx, guest.ID, name)
	if err != nil {
		return reply, err
	}
	defer use.release()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(use.lifetime, cancel)
	defer stop()

	q := link.ManagedRequest{ServiceID: row.ID, RunID: row.RunID, Port: row.Port, HealthPath: row.HealthPath, Logs: in.Action == sandboxapi.ServiceLogs, Cursor: in.Cursor}
	if in.LogRunID != row.RunID {
		q.LogRunID = in.LogRunID
	}
	observed, ok := s.observeService(ctx, name, q, row, in.Action)
	if !ok {
		reply.Unknown = true
		return reply, nil
	}
	reply.Available = true
	if row.EnvironmentRef != "" {
		q.Modes = link.ManagedModes(s.env)
		reply.ModesUnavailable = row.EnvironmentRef != sandboxapi.SandboxModeEnvironment || !observed.SupportsModes || len(q.Modes) == 0
	}
	if in.Action == sandboxapi.ServiceStart {
		if observed.Running || reply.ModesUnavailable {
			return reply, invalid
		}
		repo, err := resolve(row.SpaceID, row.RepositoryID)
		if err != nil {
			return reply, err
		}
		row.RunID = uuid.NewString()
		row.RunVersion = row.Revision + 1
		row.Epoch = observed.Epoch
		row.Allocation = name
		if err = sandboxrecords.NewServices(s.db).Save(ctx, in.Actor, id, &row, false); err != nil {
			return reply, err
		}
		reply.Service = row.ProjectService
		q.Start = true
		q.Revision = row.RunVersion
		q.Epoch = row.Epoch
		q.RunID = row.RunID
		q.Repository = repo
		q.Directory = row.Directory
		q.Command = row.Command
		observed, err = s.mgr.ManagedService(ctx, name, q)
		if err != nil || observed.RunID != row.RunID {
			reply.Unknown = true
			return reply, nil
		}
	}
	applyServiceObservation(&reply, q, observed, in.Actor == user)
	return reply, nil
}

func applyServiceObservation(reply *sandboxapi.ServiceReply, q link.ManagedRequest, observed link.ManagedResult, owner bool) {
	reply.Running = observed.Running
	reply.Ready = observed.Ready
	reply.Failed = observed.Failed
	if owner || reply.Service.RunVersion == reply.Service.Revision {
		for _, run := range observed.RecentRuns {
			reply.RecentRuns = append(reply.RecentRuns, sandboxapi.ServiceRun{RunID: run.RunID, Version: run.Version})
		}
	}
	if q.Logs && q.LogRunID != "" && observed.LogRunID != q.LogRunID {
		// A legacy Runner may have answered with the current run's log.
		reply.Gap = true
	} else {
		reply.Log = observed.Log
		reply.Gap = observed.Gap
		reply.Next = observed.Next
	}
}

func (s *Service) observeService(ctx context.Context, name string, q link.ManagedRequest, row sandboxrecords.ServiceRecord, action sandboxapi.ServiceAction) (link.ManagedResult, bool) {
	observed, err := s.mgr.ManagedService(ctx, name, q)
	if err != nil || observed.Epoch == "" {
		return observed, false
	}

	// A missing receipt in the same Runner can be a delayed dispatch. Only
	// a stop fence can retire it. A replacement Runner cannot adopt the ID.
	if row.RunID != "" && observed.RunID != row.RunID {
		if observed.Epoch == row.Epoch {
			if action != sandboxapi.ServiceStop {
				return observed, false
			}
		} else {
			observed.Exited = true
			observed.Gap = true
		}
	}
	if action == sandboxapi.ServiceStop && row.RunID != "" && !observed.Exited {
		q.Stop = true
		q.Revision = row.RunVersion
		q.Epoch = row.Epoch
		observed, err = s.mgr.ManagedService(ctx, name, q)
		if err != nil || observed.RunID != row.RunID {
			return observed, false
		}
	}

	return observed, true
}

func findService(rows []sandboxrecords.ServiceRecord, id string) sandboxrecords.ServiceRecord {
	for _, row := range rows {
		if row.ID == id {
			return row
		}
	}
	return sandboxrecords.ServiceRecord{}
}
