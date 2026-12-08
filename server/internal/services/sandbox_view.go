package services

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"

	"github.com/rs/zerolog/log"
	"golang.org/x/crypto/ssh"
)

func (s *SandboxService) guestLiveConfig(id uint) (home, root string) {
	s.mu.Lock()
	if live := s.live[id]; live != nil {
		home = live.home
		if live.sb != nil {
			root = live.sb.ConfigRoot
		}
	}
	s.mu.Unlock()
	return home, root
}

// acpHostPort resolves the live ACP host/port for a sandbox, preferring the
// in-memory connection and falling back to attaching to the running container.
func (s *SandboxService) acpHostPort(ctx context.Context, id uint) (string, int, error) {
	host, port, _, err := s.acpConnection(ctx, id)
	return host, port, err
}

// acpConnection keeps the bridge secret with its resolved address. The persisted
// token survives platform restarts, when there is no in-memory ACP connection.
func (s *SandboxService) acpConnection(ctx context.Context, id uint) (string, int, string, error) {
	row, err := s.Get(id)
	if err != nil {
		return "", 0, "", err
	}
	s.mu.Lock()
	ls := s.live[id]
	switching := ls != nil && ls.switching
	s.mu.Unlock()
	if switching {
		return "", 0, "", errSandboxSwitching
	}
	host, port, password := row.Host, row.ACPPort, row.Token
	if ls != nil && ls.sb != nil {
		host, port = ls.sb.Host, ls.sb.Port
		if password == "" {
			password = ls.sb.Password
		}
	}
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

// ErrChatModelUnknown means the sandbox did not report its current chat model.
// AlignChatSettings must not call POST /api/model in that case: that call
// restarts the coding agent. The caller keeps the already applied model for
// this turn and retries on a later one.
var ErrChatModelUnknown = errors.New("chat model unknown")

func (s *SandboxService) ChatModelSettings(ctx context.Context, id uint, chat ...string) (sandbox.ChatModelSettings, error) {
	host, port, password, err := s.acpConnection(ctx, id)
	if err != nil {
		return sandbox.ChatModelSettings{}, err
	}
	if len(chat) > 0 {
		return sandbox.GetChatModelSettingsFor(ctx, host, port, password, chat[0])
	}
	return sandbox.GetChatModelSettings(ctx, host, port, password)
}

// ChatSwitch is the outcome of aligning a chat's model settings.
type ChatSwitch struct {
	// Restarted: the settings differed, so the coding agent was restarted.
	Restarted bool
	// Resumed: the restarted agent continues its native conversation and
	// still has the dialogue.
	Resumed bool
}

// AlignChatSettings changes the default chat's model, effort and speed tier as
// one unit at a turn boundary; empty model follows the primary model. Matching
// settings do not restart the coding agent, nor does a failed read. Older
// bundles continue to support model-only switches; they cannot silently
// accept a requested reasoning effort that they do not expose.
func (s *SandboxService) AlignChatSettings(ctx context.Context, id uint, model, effort, tier string) (ChatSwitch, error) {
	host, port, password, err := s.acpConnection(ctx, id)
	if err != nil {
		return ChatSwitch{}, err
	}
	current, err := sandbox.GetChatModelSettings(ctx, host, port, password)
	if err != nil {
		return ChatSwitch{}, fmt.Errorf("%w: %w", ErrChatModelUnknown, err)
	}
	model, effort, tier = strings.TrimSpace(model), strings.TrimSpace(effort), strings.TrimSpace(tier)
	var wantTier *string
	currentTier := ""
	if current.ServiceTier != nil {
		wantTier, currentTier = &tier, *current.ServiceTier
	} else if tier != "" {
		return ChatSwitch{}, errors.New("sandbox does not expose service tiers")
	}
	var resumed bool
	if current.ReasoningEffort == nil {
		if effort != "" {
			return ChatSwitch{}, errors.New("sandbox does not expose reasoning effort")
		}
		if current.Selected == model {
			return ChatSwitch{}, nil
		}
		resumed, err = sandbox.SetChatModel(ctx, host, port, password, model)
	} else {
		if current.Selected == model && *current.ReasoningEffort == effort && currentTier == tier {
			return ChatSwitch{}, nil
		}
		resumed, err = sandbox.SetChatModelSettings(ctx, host, port, password, model, effort, wantTier)
	}
	if err != nil {
		return ChatSwitch{}, err
	}
	return ChatSwitch{Restarted: true, Resumed: resumed}, nil
}

// ACPUpstream returns the reachable "host:port" for the sandbox ACP bridge
// (session endpoint). Aligns iframe reverse-proxy dialing with chat/events.
func (s *SandboxService) ACPUpstream(ctx context.Context, id uint) (string, error) {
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
func (s *SandboxService) IDEUpstream(ctx context.Context, id uint) (string, error) {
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
			if sb, aerr := s.mgr.Attach(ctx, row.Name); aerr == nil && sb != nil && sb.CodeServerPort > 0 {
				host := sb.Host
				if host == "" {
					host = sb.SSHHost
				}
				if host == "" {
					host = "127.0.0.1"
				}
				return fmt.Sprintf("%s:%d", host, sb.CodeServerPort), nil
			}
		}
	}
	host := row.Host
	if host == "" {
		host = "127.0.0.1"
	}
	return fmt.Sprintf("%s:%d", host, row.CodeServerPort), nil
}

// resumeForAccess restores every sandbox purpose for an explicit IDE or
// terminal request. Polling/list endpoints never call it.
func (s *SandboxService) resumeForAccess(ctx context.Context, row *models.Sandbox) error {
	if s.mgr == nil || row.Name == "" {
		return nil
	}
	if err := s.soloStoppedByUser(row, false); err != nil {
		return err
	}
	_, _, err := s.EnsureRunning(ctx, row.ID)
	return err
}

// soloStoppedByUser rejects a Solo environment the user stopped (or, with
// closed, also one whose session was closed).
func (s *SandboxService) soloStoppedByUser(row *models.Sandbox, closed bool) error {
	if row.Purpose != models.SandboxPurposeSolo {
		return nil
	}
	var session models.SoloSession
	if s.db.Where("sandbox_id = ?", row.ID).First(&session).Error != nil {
		return nil
	}
	switch {
	case session.Status == models.SoloStatusStopped || session.Status == models.SoloStatusStopping:
		return errSoloStopped
	case closed && session.Status == models.SoloStatusClosed:
		return errSoloClosed
	}
	return nil
}

// DialSSH opens a root SSH client to sandbox id for the SSH gateway and holds
// it against idle reclaim until release is called. Like the web terminal it
// wakes a paused environment, but never one the user stopped. Waking, dialing
// and taking the hold share the recovery lock, so an idle save either finishes
// before the wake or sees the hold.
func (s *SandboxService) DialSSH(ctx context.Context, id uint) (*ssh.Client, func(), error) {
	row, err := s.Get(id)
	if err != nil {
		return nil, nil, errSSHNoAccess(id)
	}
	if s.mgr == nil || row.Name == "" {
		return nil, nil, errSandboxNotReady
	}
	unlock, err := s.lockSoloRecovery(ctx, row.ID)
	if err != nil {
		return nil, nil, err
	}
	defer unlock()
	// Checked under the lock: a manual stop that just finished must not be
	// undone by this wake.
	if err := s.soloStoppedByUser(row, true); err != nil {
		return nil, nil, err
	}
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

// SetSSHAdminLookup reports admin accounts for SSH gateway authorization.
func (s *SandboxService) SetSSHAdminLookup(isAdmin func(username string) bool) {
	s.mu.Lock()
	s.sshAdmin = isAdmin
	s.mu.Unlock()
}

// AuthorizeSSH lets the owner of a Solo session into its sandbox and admins
// into any sandbox. Workflow sandboxes have no owner, so only admins
// may enter them. Missing and forbidden sandboxes give the same error.
func (s *SandboxService) AuthorizeSSH(username string, id uint) error {
	row, err := s.Get(id)
	if err != nil || strings.TrimSpace(username) == "" {
		return errSSHNoAccess(id)
	}
	s.mu.Lock()
	isAdmin := s.sshAdmin
	s.mu.Unlock()
	if isAdmin != nil && isAdmin(username) {
		return nil
	}
	if row.Purpose == models.SandboxPurposeSolo {
		var n int64
		if s.db.Model(&models.SoloSession{}).Where("sandbox_id = ? AND user_id = ?", row.ID, username).Count(&n).Error == nil && n > 0 {
			return nil
		}
	}
	return errSSHNoAccess(id)
}

// EnsureRunningByName wakes an explicitly accessed environment, including a
// workflow sandbox waiting for a human response.
func (s *SandboxService) EnsureRunningByName(ctx context.Context, name string) error {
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
func (s *SandboxService) List(ctx context.Context) ([]sandboxapi.View, error) {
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
func (s *SandboxService) Get(id uint) (*models.Sandbox, error) {
	row, err := sandboxrecords.NewRecords(s.db).Get(id)
	if err != nil {
		return nil, fmt.Errorf("not found")
	}
	return row, nil
}

// ConnectionRecord loads the persisted details needed by desktop and proxy
// authorization without asking the gateway to observe the sandbox.
func (s *SandboxService) ConnectionRecord(id uint) (*sandboxapi.ConnectionRecord, error) {
	row, err := s.Get(id)
	if err != nil {
		return nil, err
	}
	return &sandboxapi.ConnectionRecord{
		ID: row.ID, Name: row.Name, ThreadID: row.ThreadID, Status: string(row.Status),
		Solo: row.Purpose == models.SandboxPurposeSolo, Running: row.Status == models.SandboxStatusRunning,
		CodeServerPort: row.CodeServerPort, ACPPort: row.ACPPort, Token: row.Token,
	}, nil
}

// GetView returns one sandbox with live-derived status (used by the UI to poll
// a "creating" sandbox until it turns running/error). It also lazily attaches
// gateway Endpoints for the detail modal; gateway failures degrade to an empty
// map so the rest of the view still succeeds.
func (s *SandboxService) GetView(ctx context.Context, id uint) (*SandboxView, error) {
	row, err := s.Get(id)
	if err != nil {
		return nil, err
	}
	v := s.view(ctx, row)
	v.Endpoints = map[string]string{}
	if gw := s.mgr.Gateway(); gw != nil {
		if gw.UsesGatewayTransport(row.Name) {
			v.EndpointTransport = "gateway"
		}
		if sb, err := gw.Get(ctx, row.Name); err != nil {
			log.Debug().Err(err).Str("sandbox", row.Name).Msg("sandbox GetView: gateway Get failed; endpoints empty")
		} else if sb != nil && sb.Endpoints != nil {
			v.Endpoints = publicSandboxEndpoints(sb.Endpoints)
		}
	}
	return &v, nil
}

// PublicView projects the public fields of the sandbox record and its live status.
func (v SandboxView) PublicView() sandboxapi.View {
	return sandboxapi.View{
		ID: v.ID, Name: v.Name, Profile: v.Profile, Purpose: string(v.Purpose), Status: string(v.Status),
		RepoURL: v.RepoURL, RunID: v.RunID, WorkflowID: v.WorkflowID, WorkflowName: v.WorkflowName,
		NodeID: v.NodeID, ThreadID: v.ThreadID, Shared: v.Shared, Error: v.Error,
		LastActiveAt: v.LastActiveAt, ModelActiveAt: v.ModelActiveAt, RecoveryKind: string(v.RecoveryKind),
		CleanupPending: v.CleanupPending, DestroyAt: v.DestroyAt, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
		ContainerStatus: string(v.ContainerStatus), Busy: v.Busy, Connected: v.Connected,
		HasCodeServer: v.HasCodeServer, HasACP: v.HasACP, Password: v.Password,
		Endpoints: v.Endpoints, EndpointTransport: v.EndpointTransport,
	}
}

// WaitReady polls a sandbox until it runs, reporting each status (pulling,
// creating, …) to onStatus. It fails on status error or when ctx ends.
func (s *SandboxService) WaitReady(ctx context.Context, id uint, onStatus func(string)) error {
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

func (s *SandboxService) view(ctx context.Context, row *models.Sandbox) SandboxView {
	return s.viewWithStatus(ctx, row, nil, false)
}

// viewWithStatus builds a SandboxView. When statusMap is non-nil (batch List path),
// ContainerStatus is looked up from the map (missing → "not_found"). When
// dockerFailed is true, every row gets "unknown". Otherwise (GetView path) a
// single docker inspect is used via mgr.Status.
func (s *SandboxService) viewWithStatus(ctx context.Context, row *models.Sandbox, statusMap map[string]string, dockerFailed bool) SandboxView {
	s.mu.Lock()
	ls := s.live[row.ID]
	busy := ls != nil && (ls.busy || ls.switching)
	if row.Purpose == models.SandboxPurposeRun && (s.runActive[row.Name] || s.runTasks[row.Name] > 0) {
		busy = true
	}
	connected := ls != nil && ls.acp != nil && ls.acp.IsConnected()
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

	v := SandboxView{
		Sandbox:         *row,
		ContainerStatus: containerStatus,
		Busy:            busy,
		Connected:       connected,
		HasCodeServer:   row.CodeServerPort > 0,
		HasACP:          row.ACPPort > 0,
		Password:        row.Token,
	}
	v.DestroyAt = nil
	if kind, ok := s.cachedRecoveryKind(row); ok && kind == models.SandboxRecoveryKindSnapshot && row.Status == models.SandboxStatusRunning && !busy && !s.keepAlive(row) && !s.externalBusy(row.ID) {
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
func (s *SandboxService) applyGatewayLifecycle(ctx context.Context, row *models.Sandbox, v *SandboxView) {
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
			_ = s.db.Model(&models.Sandbox{}).Where("id = ? AND status IN ?", row.ID, []string{string(models.SandboxStatusCreating), string(models.SandboxStatusPulling)}).
				Updates(map[string]any{"status": models.SandboxStatusPulling}).Error
		}
	case string(models.SandboxGatewayCreating):
		if local == models.SandboxStatusPulling {
			v.Status = models.SandboxStatusCreating
			_ = s.db.Model(&models.Sandbox{}).Where("id = ? AND status = ?", row.ID, models.SandboxStatusPulling).
				Updates(map[string]any{"status": models.SandboxStatusCreating}).Error
		}
	case string(models.SandboxGatewayError):
		// Leave local status; startContainer / WaitRunning will fail the row.
	}
}

func (s *SandboxService) lookupGatewayLifecycleStatus(ctx context.Context, nameOrID string) string {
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
	key := sandbox.CorrelationNameKey()
	for i := range all {
		if all[i].Labels[key] == nameOrID {
			return strings.TrimSpace(string(all[i].Status))
		}
	}
	return ""
}
