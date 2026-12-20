package resident

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/rs/zerolog/log"
	"golang.org/x/crypto/ssh"

	"github.com/cocofhu/grasp/internal/gateway"
	"github.com/cocofhu/grasp/internal/models"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/api/record"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox/api/storage"
	"github.com/cocofhu/grasp/internal/sandboxops"
)

// acpHostPort resolves the live ACP host/port for a sandbox, preferring the
// in-memory connection and falling back to attaching to the running container.
func (s *Service) acpHostPort(ctx context.Context, id uint) (string, int, error) {
	host, port, _, err := s.acpConnection(ctx, id)
	return host, port, err
}

// acpConnection keeps the bridge secret with its resolved address. The persisted
// token survives platform restarts, when there is no in-memory ACP connection.
func (s *Service) acpConnection(ctx context.Context, id uint) (string, int, string, error) {
	row, err := s.Get(id)
	if err != nil {
		return "", 0, "", err
	}
	host, port, password := row.Host, row.ACPPort, row.Token
	// Gateway listeners are local to this Grasp process. Never trust a saved
	// loopback port after restart, or fall back to it when the gateway is down.
	if s.mgr != nil && s.mgr.Gateway() != nil && s.mgr.Gateway().UsesGatewayTransport(row.Name) {
		addr, err := s.mgr.EndpointAddr(ctx, row.Name, "session")
		if err != nil {
			return "", 0, "", err
		}
		host, portString, err := net.SplitHostPort(addr)
		if err != nil {
			return "", 0, "", err
		}
		port, err := strconv.Atoi(portString)
		return host, port, password, err
	}
	if host == "" || port == 0 {
		if status := s.mgr.Status(ctx, row.Name); status != string(models.SandboxObservationRunning) {
			return "", 0, "", errSandboxNotRunning(status)
		}
		sb, aerr := s.mgr.Attach(ctx, row.Name)
		if aerr != nil {
			return "", 0, "", fmt.Errorf("attach: %w", aerr)
		}
		host, port = sb.Host, sb.Port
		if password == "" {
			password = sb.Password
		}
	}
	return host, port, password, nil
}

func (s *Service) ChatModelSettings(ctx context.Context, id uint) (gateway.ChatModelSettings, error) {
	host, port, password, err := s.acpConnection(ctx, id)
	if err != nil {
		return gateway.ChatModelSettings{}, err
	}
	return gateway.GetChatModelSettings(ctx, host, port, password)
}

// ACPUpstream returns the reachable "host:port" for the sandbox ACP bridge
// (session endpoint). Aligns iframe reverse-proxy dialing with chat/events.
func (s *Service) ACPUpstream(ctx context.Context, id uint) (string, error) {
	// Prefer the gateway-published session endpoint when available so K8s
	// ClusterIP/node hosts win over a stale DB host.
	if row, err := s.Get(id); err == nil && s.mgr != nil && row.Name != "" {
		if addr, eerr := s.mgr.EndpointAddr(ctx, row.Name, "session"); eerr == nil && strings.TrimSpace(addr) != "" {
			return addr, nil
		}
	}
	host, port, err := s.acpHostPort(ctx, id)
	if err != nil {
		return "", err
	}
	if host == "" {
		host = "127.0.0.1"
	}
	return fmt.Sprintf("%s:%d", host, port), nil
}

// IDEUpstream returns the reachable "host:port" for the sandbox code-server
// (ide endpoint). Never hard-codes 127.0.0.1; Docker gateways that publish
// loopback endpoints still resolve to 127.0.0.1:<port> naturally.
func (s *Service) IDEUpstream(ctx context.Context, id uint) (string, error) {
	row, err := s.Get(id)
	if err != nil {
		return "", err
	}
	if err := s.resumeForAccess(ctx, row); err != nil {
		return "", err
	}
	if row.CodeServerPort == 0 {
		return "", fmt.Errorf("no code-server for this sandbox")
	}
	if s.mgr != nil && row.Name != "" {
		if gw := s.mgr.Gateway(); gw != nil && gw.UsesGatewayTransport(row.Name) {
			addr, err := s.mgr.EndpointAddr(ctx, row.Name, "ide")
			if err == nil {
				return addr, nil
			}
			if rerr := s.resumeForAccess(ctx, row); rerr != nil {
				return "", rerr
			}
			return s.mgr.EndpointAddr(ctx, row.Name, "ide")
		}
		if addr, eerr := s.mgr.EndpointAddr(ctx, row.Name, "ide"); eerr == nil && strings.TrimSpace(addr) != "" {
			return addr, nil
		}
		if addr, herr := s.mgr.HostForPort(ctx, row.Name, row.CodeServerPort); herr == nil && strings.TrimSpace(addr) != "" {
			return addr, nil
		}
		if s.mgr.Status(ctx, row.Name) == string(models.SandboxObservationRunning) {
			if address, ok := s.attachedIDEAddress(ctx, row.Name); ok {
				return address, nil
			}
		}
	}
	host := row.Host
	if host == "" {
		host = "127.0.0.1"
	}
	return fmt.Sprintf("%s:%d", host, row.CodeServerPort), nil
}

func (s *Service) attachedIDEAddress(ctx context.Context, name string) (string, bool) {
	sb, err := s.mgr.Attach(ctx, name)
	if err != nil || sb == nil || sb.CodeServerPort <= 0 {
		return "", false
	}
	host := sb.Host
	if host == "" {
		host = sb.SSHHost
	}
	if host == "" {
		host = "127.0.0.1"
	}
	return fmt.Sprintf("%s:%d", host, sb.CodeServerPort), true
}

// resumeForAccess restores the project workspace for an explicit IDE or
// terminal request. Polling/list endpoints never call it.
func (s *Service) resumeForAccess(ctx context.Context, row *sandboxrecord.Resident) error {
	if s.mgr == nil || row.Name == "" {
		return nil
	}
	_, _, err := s.EnsureRunning(ctx, row.ID)
	return err
}

// DialSSH opens a root SSH client to sandbox id for the SSH gateway and holds
// it against idle reclaim until release is called. Like the web terminal it
// wakes a paused project. Waking, dialing
// and taking the hold share the recovery lock, so an idle save either finishes
// before the wake or sees the hold.
func (s *Service) DialSSH(ctx context.Context, id uint) (*ssh.Client, func(), error) {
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
	sb, _, err := s.ensureRunningLocked(ctx, row.ID)
	if err != nil {
		return nil, nil, err
	}
	cli, err := sb.DialSSH(ctx)
	if err != nil {
		return nil, nil, err
	}
	return cli, s.AcquireExternalSession(row.ID), nil
}

// AuthorizeSSH does not reveal whether another user's project exists.
func (s *Service) AuthorizeSSH(username string, id uint) error {
	row, err := s.Get(id)
	if err != nil || !row.OwnedBy(username) || row.CleanupPending {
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

// List returns all interactive sandboxes with live-derived status.
// Container statuses are filled from a single batch docker ps (ListStatuses)
// instead of N serial inspects. If Docker is unavailable, every row gets
// ContainerStatus "unknown" and the list still succeeds (HTTP 200).
func (s *Service) List(ctx context.Context) ([]sandboxapi.View, error) {
	rows, err := sandboxrecords.NewRecords(s.db).List()
	if err != nil {
		return nil, err
	}
	statusMap, dockerErr := s.mgr.ListStatuses(ctx)
	if dockerErr != nil {
		log.Warn().Err(dockerErr).Msg("sandbox list: batch docker ps failed; container status unknown")
	}
	out := make([]sandboxapi.View, 0, len(rows))
	for i := range rows {
		out = append(out, s.viewWithStatus(ctx, &rows[i], statusMap, dockerErr != nil).PublicView())
	}
	return out, nil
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
func (s *Service) ConnectionRecord(id uint) (*sandboxapi.ConnectionRecord, error) {
	row, err := s.Get(id)
	if err != nil {
		return nil, err
	}
	if !row.HasProject() {
		return nil, fmt.Errorf("not found")
	}
	return &sandboxapi.ConnectionRecord{
		ID: row.ID, ProjectOwner: row.ProjectOwner, Name: row.Name, Status: string(row.Status),
		Running:        row.Status == models.SandboxStatusRunning,
		CodeServerPort: row.CodeServerPort, ACPPort: row.ACPPort, Token: row.Token,
	}, nil
}

// GetView returns one sandbox with live-derived status (used by the UI to poll
// a "creating" sandbox until it turns running/error). It also lazily attaches
// gateway Endpoints for the detail modal; gateway failures degrade to an empty
// map so the rest of the view still succeeds.
func (s *Service) GetView(ctx context.Context, id uint) (*sandboxops.ResidentView, error) {
	record, err := s.Get(id)
	if err != nil {
		return nil, err
	}
	view := s.view(ctx, record)
	view.Endpoints = map[string]string{}
	if gw := s.mgr.Gateway(); gw != nil {
		if gw.UsesGatewayTransport(record.Name) {
			view.EndpointTransport = "gateway"
		}
		if guest, err := gw.Get(ctx, record.Name); err != nil {
			log.Debug().Err(err).Str("sandbox", record.Name).Msg("sandbox GetView: gateway Get failed; endpoints empty")
		} else if guest != nil && guest.Endpoints != nil {
			view.Endpoints = publicSandboxEndpoints(guest.Endpoints)
		}
	}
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
		case models.SandboxStatusRunning:
			return nil
		case models.SandboxStatusError:
			if v.Error != "" {
				return errors.New(v.Error)
			}
			return errors.New("sandbox error")
		} //exhaustive:ignore Running and error settle readiness. Other statuses continue polling.
		wait := time.Second
		if v.Status == models.SandboxStatusPulling {
			wait = 2 * time.Second
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("sandbox not ready (%s): %w", v.Status, ctx.Err())
		case <-time.After(wait):
		}
	}
}

var userVisibleEndpointKeys = map[string]struct{}{
	"session": {},
	"ide":     {},
	"ssh":     {},
}

// publicSandboxEndpoints is the user-side GetView whitelist: only session/ide/ssh.
// Named cdp/novnc, numeric 9222/6080, and host:port values ending in those
// ports are dropped. VNC WS paths are not written here — the UI builds them.
func publicSandboxEndpoints(eps map[string]string) map[string]string {
	out := map[string]string{}
	if eps == nil {
		return out
	}
	for k, v := range eps {
		if _, ok := userVisibleEndpointKeys[k]; !ok {
			continue
		}
		if isSensitiveDirectAddr(v) {
			continue
		}
		out[k] = v
	}
	return out
}

func isSensitiveDirectAddr(addr string) bool {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return false
	}
	return strings.HasSuffix(addr, ":9222") || strings.HasSuffix(addr, ":6080")
}

func (s *Service) view(ctx context.Context, row *sandboxrecord.Resident) sandboxops.ResidentView {
	return s.viewWithStatus(ctx, row, nil, false)
}

// viewWithStatus builds a sandboxops.ResidentView. When statusMap is non-nil (batch List path),
// ContainerStatus is looked up from the map (missing → "not_found"). When
// dockerFailed is true, every row gets "unknown". Otherwise (GetView path) a
// single docker inspect is used via mgr.Status.
func (s *Service) viewWithStatus(ctx context.Context, row *sandboxrecord.Resident, statusMap map[string]string, dockerFailed bool) sandboxops.ResidentView {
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

	var containerStatus models.SandboxObservationStatus
	switch {
	case dockerFailed:
		containerStatus = models.SandboxObservationUnknown
	case statusMap != nil:
		if st, ok := statusMap[row.Name]; ok {
			containerStatus = models.SandboxObservationStatus(st)
		} else {
			containerStatus = models.SandboxObservationNotFound
		}
	default:
		containerStatus = models.SandboxObservationStatus(s.mgr.Status(ctx, row.Name))
	}

	v := sandboxops.ResidentView{
		Resident:        *row,
		ContainerStatus: containerStatus,
		Busy:            busy,
		Connected:       connected,
		HasCodeServer:   row.CodeServerPort > 0,
		HasACP:          row.ACPPort > 0,
		Password:        row.Token,
	}
	v.DestroyAt = nil
	if kind, ok := s.cachedRecoveryKind(row); ok && kind == models.SandboxRecoveryKindSnapshot && row.Status == models.SandboxStatusRunning && !busy && !row.KeepAlive && !s.externalBusy(row.ID) {
		deadline := s.reclaimIdleSince(row).Add(s.IdleTTL())
		v.DestroyAt = &deadline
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
	local := models.SandboxStatus(strings.TrimSpace(string(row.Status)))
	if local != models.SandboxStatusCreating && local != models.SandboxStatusPulling {
		return
	}
	gwStatus := s.lookupGatewayLifecycleStatus(ctx, row.Name)
	switch gwStatus {
	case string(models.SandboxGatewayPulling):
		v.Status = models.SandboxStatusPulling
		// Best-effort persist so list badges stay aligned without waiting for Register.
		if local != models.SandboxStatusPulling {
			_ = sandboxrecords.NewRecords(s.db).UpdatePulling(row.ID)
		}
	case string(models.SandboxGatewayCreating):
		if local == models.SandboxStatusPulling {
			v.Status = models.SandboxStatusCreating
			_ = sandboxrecords.NewRecords(s.db).UpdateCreating(row.ID)
		}
	case string(models.SandboxGatewayError):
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
	if sb, err := gw.Get(ctx, nameOrID); err == nil && sb != nil {
		return strings.TrimSpace(string(sb.Status))
	}
	all, err := s.mgr.ListManaged(ctx)
	if err != nil {
		return ""
	}
	key := gateway.CorrelationNameKey()
	for i := range all {
		if all[i].Labels[key] == nameOrID {
			return strings.TrimSpace(string(all[i].Status))
		}
	}
	return ""
}
