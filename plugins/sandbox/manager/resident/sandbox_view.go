package resident

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog/log"
	"golang.org/x/crypto/ssh"

	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

// acpConnection keeps the bridge secret with its resolved address. The persisted
// token survives platform restarts, when there is no in-memory ACP connection.
func (s *Service) acpConnection(ctx context.Context, id uint) (string, int, string, error) {
	row, err := s.Get(id)
	if err != nil {
		return "", 0, "", err
	}
	if s.mgr == nil || s.mgr.Gateway() == nil {
		return "", 0, "", fmt.Errorf("runner unavailable")
	}
	addr, err := s.mgr.EndpointAddr(ctx, row.Name, "session")
	if err != nil {
		return "", 0, "", err
	}
	host, portString, err := net.SplitHostPort(addr)
	if err != nil {
		return "", 0, "", err
	}
	port, err := strconv.Atoi(portString)
	if err != nil || host == "" || port < 1 || port > 65535 {
		return "", 0, "", errors.New("invalid session endpoint")
	}
	return host, port, row.Token, nil
}

func (s *Service) ChatModelSettings(ctx context.Context, id uint) (gateway.ChatModelSettings, error) {
	host, port, password, err := s.acpConnection(ctx, id)
	if err != nil {
		return gateway.ChatModelSettings{}, err
	}
	return gateway.GetChatModelSettings(ctx, host, port, password)
}

// IDEUpstream uses the adapter returned by the current attach or restore.
func (s *Service) IDEUpstream(ctx context.Context, id uint) (string, error) {
	if s.mgr == nil || s.mgr.Gateway() == nil {
		return "", errors.New("runner unavailable")
	}
	sb, _, err := s.EnsureRunning(ctx, id)
	if err != nil {
		return "", err
	}
	if sb.IDEAddress == "" {
		return "", errors.New("sandbox has no IDE endpoint")
	}
	return sb.IDEAddress, nil
}

// resumeForAccess restores the project for an explicit terminal or preview request.
func (s *Service) resumeForAccess(ctx context.Context, row *sandboxrecord.Resident) error {
	if s.mgr == nil || row.Name == "" {
		return nil
	}
	_, _, err := s.ensureObserved(ctx, row)
	return err
}

// DialSSH opens a root SSH client to sandbox id for the SSH gateway and holds
// it against idle reclaim until release is called. Like the web terminal it
// wakes a paused project. Waking, dialing
// and taking the hold share the recovery lock, so an idle save either finishes
// before the wake or sees the hold.
func (s *Service) DialSSH(ctx context.Context, id uint) (*ssh.Client, func(), error) {
	return s.dialSSH(ctx, id, workspaceLease)
}

func (s *Service) dialSSH(ctx context.Context, id uint, ttl time.Duration) (*ssh.Client, func(), error) {
	row, err := s.Get(id)
	if err != nil {
		return nil, nil, errSSHNoAccess(id)
	}
	if s.mgr == nil || row.Name == "" {
		return nil, nil, errSandboxNotReady
	}
	unlock, err := s.lockSandboxRecovery(ctx, row.ID)
	if err != nil {
		return nil, nil, err
	}
	defer unlock()
	sb, _, err := s.ensureRunningLocked(ctx, row)
	if err != nil {
		return nil, nil, err
	}
	cli, err := sb.DialSSH(ctx)
	if err != nil {
		return nil, nil, err
	}
	release, err := s.holdExternalSession(ctx, row.ID, cli, ttl)
	if err != nil {
		_ = cli.Close()
		return nil, nil, err
	}
	return cli.Client, release, nil
}

// AuthorizeSSH does not reveal whether another user's project exists.
func (s *Service) AuthorizeSSH(username string, id uint) error {
	row, err := sandboxrecords.NewRecords(s.db).GetOwned(context.Background(), id, username)
	if err != nil || row.CleanupPending {
		return errSSHNoAccess(id)
	}
	return nil
}

// EnsureRunningByName wakes an explicitly accessed project.
func (s *Service) EnsureRunningByName(ctx context.Context, name string) error {
	row, err := sandboxrecords.NewRecords(s.db).ByName(name)
	if err != nil {
		return err
	}
	return s.resumeForAccess(ctx, row)
}

// List returns the full inventory for installation-wide operations.
func (s *Service) List(ctx context.Context) ([]sandboxapi.View, error) {
	rows, err := sandboxrecords.NewRecords(s.db).List()
	if err != nil {
		return nil, err
	}
	return s.views(ctx, rows), nil
}

// ListOwned never evaluates gateway lifecycle or activity for another owner.
func (s *Service) ListOwned(ctx context.Context, owner string) ([]sandboxapi.View, error) {
	rows, err := sandboxrecords.NewRecords(s.db).ListOwned(ctx, owner)
	if err != nil {
		return nil, err
	}
	return s.views(ctx, rows), nil
}

// Share the pool inventory and lazily read the idle policy once per list.
func (s *Service) views(ctx context.Context, rows []sandboxrecord.Resident) []sandboxapi.View {
	if len(rows) == 0 {
		return []sandboxapi.View{}
	}
	idleTTL := sync.OnceValues(func() (time.Duration, error) { return s.sharedIdleTTL(ctx) })
	inventory := s.mgr.ManagedInventory(ctx)
	statusMap := inventory.Statuses()
	if err := inventory.Err(); err != nil {
		log.Warn().Err(err).Msg("sandbox list: gateway status unavailable")
	}
	out := make([]sandboxapi.View, 0, len(rows))
	for i := range rows {
		out = append(out, s.viewWithStatus(ctx, &rows[i], statusMap, !inventory.Observed(rows[i].Name), idleTTL).PublicView())
	}
	return out
}

// Get returns the persisted record for one sandbox.
func (s *Service) Get(id uint) (*sandboxrecord.Resident, error) {
	row, err := sandboxrecords.NewRecords(s.db).Get(id)
	if err != nil {
		return nil, fmt.Errorf("not found")
	}
	return row, nil
}

// ConnectionRecord loads the persisted details needed by desktop and proxy
// authorization without asking the gateway to observe the sandbox.
func (s *Service) ConnectionRecord(ctx context.Context, id uint, owner string) (*sandboxapi.ConnectionRecord, error) {
	row, err := sandboxrecords.NewRecords(s.db).GetOwned(ctx, id, owner)
	if err != nil {
		return nil, fmt.Errorf("not found")
	}
	return &sandboxapi.ConnectionRecord{
		ID: row.ID, ProjectOwner: row.ProjectOwner, Name: row.Name, Status: string(row.Status),
		Running:     row.Status == sandboxstate.SandboxStatusRunning,
		SupportsIDE: row.SupportsIDE, SupportsACP: row.SupportsACP, Token: row.Token,
	}, nil
}

// CanWriteClipboard revalidates a long-lived viewer against both the current
// project owner and guest identity before each clipboard operation.
func (s *Service) CanWriteClipboard(ctx context.Context, row *sandboxapi.ConnectionRecord, owner string) bool {
	if row == nil || owner == "" || row.ProjectOwner != owner {
		return false
	}
	current, err := s.ConnectionRecord(ctx, row.ID, owner)
	return err == nil && current.Name == row.Name && current.Running
}

// GetView returns the live status used while a sandbox starts.
func (s *Service) GetView(ctx context.Context, id uint) (*sandboxops.ResidentView, error) {
	record, err := s.Get(id)
	if err != nil {
		return nil, err
	}
	view := s.view(ctx, record)
	return &view, nil
}

// WaitReady polls a sandbox until it runs, reporting each status (pulling,
// creating, …) to onStatus. It fails on status error or when ctx ends.
func (s *Service) WaitReady(ctx context.Context, id uint, onStatus func(string)) error {
	for {
		row, err := s.Get(id)
		if err != nil {
			return err
		}
		v := s.view(ctx, row)
		if onStatus != nil {
			onStatus(string(v.Status))
		}
		switch v.Status {
		case sandboxstate.SandboxStatusRunning:
			return nil
		case sandboxstate.SandboxStatusError:
			if v.Error != "" {
				return errors.New(v.Error)
			}
			return errors.New("sandbox error")
		} //exhaustive:ignore Running and error settle readiness. Other statuses continue polling.
		wait := time.Second
		if v.Status == sandboxstate.SandboxStatusPulling {
			wait = 2 * time.Second
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("sandbox not ready (%s): %w", v.Status, ctx.Err())
		case <-time.After(wait):
		}
	}
}

func (s *Service) view(ctx context.Context, row *sandboxrecord.Resident) sandboxops.ResidentView {
	return s.viewWithStatus(ctx, row, nil, false, func() (time.Duration, error) { return s.sharedIdleTTL(ctx) })
}

// viewWithStatus uses the list result when available. Only the detail view
// queries the gateway for one sandbox.
func (s *Service) viewWithStatus(ctx context.Context, row *sandboxrecord.Resident, statusMap map[string]string, listFailed bool, idleTTL func() (time.Duration, error)) sandboxops.ResidentView {
	busy := s.modelBusy(row)
	s.mu.Lock()
	connected := false
	for _, chat := range s.chats {
		if chat.sandboxID == row.ID && chat.client.IsConnected() {
			connected = true
			break
		}
	}
	s.mu.Unlock()

	var containerStatus sandboxstate.SandboxObservationStatus
	switch {
	case listFailed:
		containerStatus = sandboxstate.SandboxObservationUnknown
	case statusMap != nil:
		if st, ok := statusMap[row.Name]; ok {
			containerStatus = sandboxstate.SandboxObservationStatus(st)
		} else {
			containerStatus = sandboxstate.SandboxObservationNotFound
		}
	default:
		containerStatus = sandboxstate.SandboxObservationStatus(s.mgr.Status(ctx, row.Name))
	}

	v := sandboxops.ResidentView{
		Resident:        *row,
		ContainerStatus: containerStatus,
		Busy:            busy,
		Connected:       connected,
		HasCodeServer:   row.SupportsIDE,
		HasACP:          row.SupportsACP,
	}
	v.DestroyAt = nil
	if kind, ok := s.cachedRecoveryKind(row); ok && kind == sandboxstate.SandboxRecoveryKindSnapshot && row.Status == sandboxstate.SandboxStatusRunning && !busy && !row.KeepAlive && !s.externalInUse(row) {
		if ttl, err := idleTTL(); err == nil {
			deadline := s.reclaimIdleSince(row).Add(ttl)
			v.DestroyAt = &deadline
		}
	}
	s.applyGatewayLifecycle(ctx, row, &v)
	return v
}

// applyGatewayLifecycle overlays gateway store status onto a still-booting
// local row so UI polls see status=pulling while the image downloads (plan g2.2).
// Local DB may still say "creating" because WaitRunning blocks inside Manager.Create;
// the gateway record (by id or grasp.name correlation) is the source of truth.
func (s *Service) applyGatewayLifecycle(ctx context.Context, row *sandboxrecord.Resident, v *sandboxops.ResidentView) {
	if row == nil || v == nil {
		return
	}
	local := sandboxstate.SandboxStatus(strings.TrimSpace(string(row.Status)))
	if local != sandboxstate.SandboxStatusCreating && local != sandboxstate.SandboxStatusPulling {
		return
	}
	gwStatus := s.lookupGatewayLifecycleStatus(ctx, row.Name)
	switch gwStatus {
	case string(sandboxstate.SandboxGatewayPulling):
		v.Status = sandboxstate.SandboxStatusPulling
		// Best-effort persist so list badges stay aligned without waiting for Register.
		if local != sandboxstate.SandboxStatusPulling {
			_ = sandboxrecords.NewRecords(s.db).UpdatePulling(row.ID)
		}
	case string(sandboxstate.SandboxGatewayCreating):
		if local == sandboxstate.SandboxStatusPulling {
			v.Status = sandboxstate.SandboxStatusCreating
			_ = sandboxrecords.NewRecords(s.db).UpdateCreating(row.ID)
		}
	case string(sandboxstate.SandboxGatewayError):
		// Leave local status; startContainer / WaitRunning will fail the row.
	}
}

func (s *Service) lookupGatewayLifecycleStatus(ctx context.Context, nameOrID string) string {
	nameOrID = strings.TrimSpace(nameOrID)
	if nameOrID == "" || s.mgr == nil {
		return ""
	}
	gw := s.mgr.Gateway()
	if gw == nil {
		return ""
	}
	if sb, err := gw.Inspect(ctx, nameOrID); err == nil && sb != nil {
		return strings.TrimSpace(string(sb.Status))
	}
	all := s.mgr.ManagedInventory(ctx).Guests
	key := gateway.CorrelationNameKey()
	for i := range all {
		if all[i].Labels[key] == nameOrID {
			return strings.TrimSpace(string(all[i].Status))
		}
	}
	return ""
}
