package resident

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/rs/zerolog/log"

	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	workspaceapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/workspace"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
	"github.com/cocofhu/grasp/plugins/sandbox/runtime"
	"github.com/cocofhu/grasp/plugins/storage/blob"
	"github.com/cocofhu/grasp/plugins/usage/api/tokens"
	"github.com/cocofhu/grasp/plugins/usage/api/usageinput"
)

var _ sandboxops.ProjectRuntime = (*Service)(nil)

type sessionBridge struct {
	sandboxID uint
	client    *gateway.ACPClient
	// The database epoch increases for each activation in this session.
	// Hold busy through preparation of the observer and replay of its snapshot,
	// before the remote operation can be published as an in-flight turn.
	epoch    int64
	busy     bool
	observer bool
}

// ObservingTurn checks the operation attached to this controller before
// accepting a cancel request for a recovered turn.
func (s *Service) ObservingTurn(sessionID, turnID string) bool {
	client := s.SessionClient(sessionID)
	return client != nil && client.IsConnected() && turnID != "" && client.InFlightOpID() == gateway.TurnOperation(turnID)
}

// SessionClient is only used for operations on an already-authorized session.
func (s *Service) SessionClient(sessionID string) *gateway.ACPClient {
	s.mu.Lock()
	defer s.mu.Unlock()
	if b := s.chats[sessionID]; b != nil {
		return b.client
	}
	return nil
}

// detachSession only unlinks the selected incarnation. A delayed cleanup
// callback must not tear down a replacement chat with the same session ID.
func (s *Service) detachSession(id string, client *gateway.ACPClient) {
	s.mu.Lock()
	b := s.chats[id]
	if b == nil || b.client != client {
		s.mu.Unlock()
		return
	}
	delete(s.chats, id)
	s.mu.Unlock()
	s.closeSessionClient(client)
}

func (s *Service) closeSessionClient(client *gateway.ACPClient) {
	client.Close()
	if s.chatLogins != nil {
		s.chatLogins.ForgetChat(client.ChatID())
	}
}

func (s *Service) disconnectSessions(sandboxID uint) {
	s.mu.Lock()
	keys := make(map[string]*gateway.ACPClient)
	for id, b := range s.chats {
		if b.sandboxID == sandboxID {
			keys[id] = b.client
		}
	}
	s.mu.Unlock()
	for id, client := range keys {
		s.detachSession(id, client)
	}
}

func (s *Service) chatLocation(row conversationapi.ChatBinding) (*sandboxrecord.Resident, error) {
	sb, err := s.Get(row.SandboxID)
	if err != nil {
		return nil, err
	}
	if row.ChatID == "" || !sb.MatchesProject(row.ProjectID, row.UserID) || sb.CleanupPending {
		return nil, errors.New("session does not own the selected environment")
	}
	return sb, nil
}

// authorizedChat attaches to an existing guest only. The caller holds this
// chat's lifecycle lock, so a close cannot pass admission concurrently.
func (s *Service) authorizedChat(ctx context.Context, row conversationapi.ChatBinding, agent agentapi.Agent, newPrompt bool) (*gateway.Sandbox, error) {
	current, err := s.sessions.ChatBinding(ctx, row.ID)
	if err != nil || !current.Running || agent.Name != row.AgentName || !sameChatScope(current, row) {
		return nil, errors.New("agent session no longer current")
	}
	// Re-resolve a stale selection before starting a prompt. A reconnect
	// observes an already submitted operation with its own resolved route.
	// The saved selection can be empty or belong to the next prompt.
	if newPrompt && current != row {
		return nil, sandboxops.ErrChatSelectionChanged
	}
	owner, err := s.chatLocation(row)
	if err != nil {
		return nil, err
	}
	if owner.Status != sandboxstate.SandboxStatusRunning {
		return nil, errors.New("project environment is not running")
	}
	if row.WorkDir == "" || path.IsAbs(row.WorkDir) || path.Clean(row.WorkDir) != row.WorkDir || row.WorkDir == ".." || strings.HasPrefix(row.WorkDir, "../") {
		return nil, errors.New("invalid session directory")
	}
	sb, err := s.conversationHandle(ctx, owner.ID)
	if err != nil {
		return nil, err
	}
	sb.Password = owner.Token
	// Never bind an incarnation awaiting release. Cleanup of other chats
	// belongs to the project reconciler, outside this chat's admission.
	if slices.Contains(owner.PendingChatReleases, row.ChatID) {
		return nil, errors.New("agent session is awaiting release")
	}
	return sb, nil
}

func (s *Service) trackChat(row conversationapi.ChatBinding, client *gateway.ACPClient, observerEpoch int64) *sessionBridge {
	b := &sessionBridge{sandboxID: row.SandboxID, client: client, epoch: observerEpoch, observer: observerEpoch > 0, busy: observerEpoch > 0}
	s.mu.Lock()
	if s.chats == nil {
		s.chats = make(map[string]*sessionBridge)
	}
	s.chats[row.ID] = b
	s.mu.Unlock()
	return b
}

func (s *Service) beginPrompt(ctx context.Context, row conversationapi.ChatBinding) *sessionBridge {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := s.chats[row.ID]
	if b == nil || b.busy || b.observer || b.client.ChatID() != row.ChatID {
		return nil
	}
	_, epoch := gateway.ExecutionIdentity(ctx)
	b.epoch = max(b.epoch, epoch)
	b.busy = true
	return b
}

func (s *Service) finishChat(b *sessionBridge) {
	s.mu.Lock()
	b.busy = false
	s.mu.Unlock()
}

// sameChatScope compares the binding admitted for this turn. A model selection
// made during provider startup belongs to the following turn. All lifecycle,
// directory, authorization and context fields must still match.
func sameChatScope(current, admitted conversationapi.ChatBinding) bool {
	current.CurrentConfigurationID = admitted.CurrentConfigurationID
	current.CurrentModelID = admitted.CurrentModelID
	current.CurrentReasoningEffort = admitted.CurrentReasoningEffort
	current.CurrentServiceTier = admitted.CurrentServiceTier
	return current == admitted
}

// BindChat resolves current authorization on every turn. Preparing files in
// the host's private temporary directory cannot mutate the shared workspace.
func (s *Service) BindChat(ctx context.Context, row conversationapi.ChatBinding, agent agentapi.Agent, effort string) (map[string]string, error) {
	unlock, err := s.lockChat(ctx, row.ID)
	if err != nil {
		return nil, err
	}
	defer unlock()
	sb, err := s.authorizedChat(ctx, row, agent, true)
	if err != nil {
		return nil, err
	}
	var sources map[string]string
	prepared, err := (sandboxLaunchAdapter{service: s}).planner().Prepare(sandboxops.LaunchRequest{
		ChatID: row.ChatID, Profile: row.AgentName, Agent: launchAgentInput(agent),
		InitialChatModel: row.CurrentModelID, InitialChatReasoningEffort: &effort, InitialChatServiceTier: &row.CurrentServiceTier,
		OnEnv: func(m map[string]string) { sources = m },
	})
	if err != nil {
		return nil, err
	}
	spec := prepared.Spec
	defer func() { _ = os.RemoveAll(spec.ConfigHome) }()
	var grants []string
	if agent.Capabilities != nil {
		grants = agent.Capabilities.Tools
	}
	// Stage the complete configuration atomically on the session runtime.
	// The gateway reuses the provider for identical configuration.
	if s.tools != nil {
		s.tools.SetActiveSession(row.ID, agent.Capabilities)
		spec.PlatformTools = s.tools.PlatformTools(agent.Capabilities)
	}
	prior := s.SessionClient(row.ID)
	if prior != nil && (prior.ChatID() != row.ChatID || row.ContextResetPending != "") {
		id := prior.ChatID()
		s.detachSession(row.ID, prior)
		prior = nil
		if id != row.ChatID {
			if err := sb.CloseChat(ctx, id); err != nil {
				return nil, err
			}
		}
	}
	client, err := sb.OpenOrReuseChat(ctx, row.ChatID, spec, workspaceapi.GuestDir(sb.WorkspaceDir, row.WorkDir), runtime.MCPServersJSON(prepared.MCP), grants, prior)
	if prior != nil && prior != client {
		s.detachSession(row.ID, prior)
	}
	if err != nil {
		return nil, err
	}
	if row.ContextResetPending != "" {
		if err = client.RestartChatContext(ctx); err != nil {
			client.Close()
			return nil, err
		}
	}
	if s.chatLogins != nil {
		s.chatLogins.RegisterChat(row.ChatID, sb, prepared.CodexCredentialID, prepared.Backend, gateway.ChatConfigRoot(row.ChatID, spec.ConfigRoot), prepared.CodexVersion)
	}
	s.trackChat(row, client, 0)
	// The owner could have cancelled while provider initialization was in flight.
	current, err := s.sessions.ChatBinding(ctx, row.ID)
	changed := !sameChatScope(current, row)
	if err != nil || changed || ctx.Err() != nil {
		s.detachSession(row.ID, client)
		if err == nil && changed {
			_ = sb.CloseChat(context.WithoutCancel(ctx), row.ChatID)
		}
		return nil, errors.New("agent session changed during start")
	}
	return sources, nil
}

// RunChat uses the exact bridge incarnation prepared for this queue item.
func (s *Service) RunChat(ctx context.Context, row conversationapi.ChatBinding, text string, images []blob.PromptImage, execution *message.ChatExecution, onEvent func(json.RawMessage)) (*tokens.TokenUsage, tokens.TokenUsageByModel, error) {
	b := s.beginPrompt(ctx, row)
	if b == nil {
		return nil, nil, errors.New("agent session expired")
	}
	defer s.finishChat(b)
	if base := s.mcpEndpoint.URL(); base != "" {
		ctx = gateway.WithPlatformEndpoint(ctx, base+"/mcp/sessions/"+url.PathEscape(row.ID))
	}
	client := b.client
	defer s.MarkModelActivity(row.SandboxID)
	send := func() (*gateway.ChatResult, error) {
		client.WithExecution(execution)
		result, err := client.StartTurn(ctx, text, images, onEvent)
		// Report each attempt before a login retry combines their usage.
		if result != nil && s.usage != nil {
			s.usage.Report(ctx, turnUsage(row, result, err))
		}
		return result, err
	}
	var result *gateway.ChatResult
	var err error
	if s.chatLogins != nil && !gateway.IsCompaction(ctx) {
		result, err = s.chatLogins.ChatTurn(ctx, row.ChatID, send)
	} else {
		result, err = send()
	}
	usage, byModel, err := chatUsageResult(ctx, client, result, err)
	if usage != nil && s.usage != nil {
		usage.LedgerRecorded = true
	}
	// An unconfirmed write has no result yet. Detach before the same
	// controller tries to observe its original operation at this epoch.
	if errors.Is(err, gateway.ErrResumePending) {
		s.detachSession(row.ID, client)
	}
	return usage, byModel, err
}

// ResumeTurn observes the exact operation submitted before a disconnect.
// It never provisions a CLI, sends another prompt or retries a login failure.
func (s *Service) ResumeTurn(ctx context.Context, row conversationapi.ChatBinding, agent agentapi.Agent, turnID string, execution *message.ChatExecution, onEvent func(json.RawMessage)) (*usageinput.Report, error) {
	if turnID == "" {
		return nil, errors.New("missing operation ID")
	}
	operation, epoch := gateway.ExecutionIdentity(ctx)
	if operation != turnID || epoch <= 0 {
		return nil, gateway.ErrResumePending
	}
	b, err := s.reconnectChat(ctx, row, agent, execution, epoch)
	if err != nil {
		return nil, errors.Join(gateway.ErrResumePending, err)
	}
	defer s.finishChat(b)
	client := b.client
	defer s.MarkModelActivity(row.SandboxID)
	result, err := client.ResumeTurn(ctx, turnID, onEvent)
	definitive := errors.Is(err, gateway.ErrTurnNotAdmitted) || errors.Is(err, gateway.ErrWorkerLost)
	if errors.Is(err, gateway.ErrResumePending) || ctx.Err() == nil && !definitive &&
		(result == nil || result.Interrupted && result.StopReason == gateway.ACPStopUnset) {
		s.detachSession(row.ID, client)
		return nil, errors.Join(gateway.ErrResumePending, err)
	}
	if result == nil {
		s.detachSession(row.ID, client)
		return nil, err
	}
	report := turnUsage(row, result, err)
	report.Usage, report.ByModel, err = chatUsageResult(ctx, client, result, err)
	return &report, err
}

// Keep the chat available for cancellation and steering while waiting. Only
// admission is serialized. An in-progress turn must never block CloseChat.
func (s *Service) reconnectChat(ctx context.Context, row conversationapi.ChatBinding, agent agentapi.Agent, execution *message.ChatExecution, epoch int64) (*sessionBridge, error) {
	unlock, err := s.lockChat(ctx, row.ID)
	if err != nil {
		return nil, err
	}
	defer unlock()
	sb, err := s.authorizedChat(ctx, row, agent, false)
	if err != nil {
		return nil, err
	}
	// A prior prompt can leave an idle socket here while a peer handles the
	// next turn. Retire only that socket, never the guest's conversation.
	s.mu.Lock()
	prior := s.chats[row.ID]
	if prior != nil {
		if prior.busy || prior.epoch >= epoch {
			s.mu.Unlock()
			return nil, errors.New("agent session already attached")
		}
		delete(s.chats, row.ID)
	}
	s.mu.Unlock()
	if prior != nil {
		s.closeSessionClient(prior.client)
	}
	if s.tools != nil {
		s.tools.SetActiveSession(row.ID, agent.Capabilities)
	}
	client := sb.ACP().WithChatID(row.ChatID).WithExecution(execution)
	if execution != nil {
		client.WithBridgeModel(execution.ModelID)
	}
	return s.trackChat(row, client, epoch), nil
}

// CloseChat revokes the session's scope without waking a sleeping project.
func (s *Service) CloseChat(ctx context.Context, row conversationapi.ChatBinding) error {
	if row.SandboxID == 0 || row.ChatID == "" {
		return nil
	}
	unlock, err := s.lockChat(ctx, row.ID)
	if err != nil {
		return err
	}
	defer unlock()
	current, err := s.sessions.ChatBinding(ctx, row.ID)
	if err != nil {
		return err
	}
	// A delayed close must not terminate a freshly resumed worker or revoke its tools.
	if current.ChatID != row.ChatID || current.SandboxID != row.SandboxID || current.UserID != row.UserID ||
		current.ChatVersion != row.ChatVersion || current.Closing != row.Closing {
		return nil
	}
	if client := s.SessionClient(row.ID); client != nil && client.ChatID() == row.ChatID {
		s.detachSession(row.ID, client)
	}
	if s.tools != nil && row.ID != "" {
		s.tools.ReleaseSession(row.ID, "session closed")
	}
	unpin, err := s.pinChatRelease(ctx, row)
	if err != nil || unpin == nil {
		return err
	}
	defer unpin()
	sb, err := s.conversationHandle(ctx, row.SandboxID)
	if err != nil {
		return err
	}
	return sb.CloseChat(ctx, row.ChatID)
}

// pinChatRelease orders a close against a save/resume. Once the running
// resident has a shared reader lease, a slow DELETE cannot block a sibling
// from entering. A stopped guest records the exact incarnation for cleanup.
func (s *Service) pinChatRelease(ctx context.Context, row conversationapi.ChatBinding) (func(), error) {
	release, err := s.lockSandboxRecovery(ctx, row.SandboxID)
	if err != nil {
		return nil, err
	}
	defer release()
	owner, err := s.chatLocation(row)
	if err != nil {
		// A destroyed resident has already released every worker. Keep the
		// stop pending on a failed lookup or an ownership mismatch.
		if exists, checkErr := sandboxrecords.NewRecords(s.db).HasResident(row.SandboxID); checkErr == nil && !exists {
			return nil, nil
		}
		return nil, err
	}
	if owner.Status != sandboxstate.SandboxStatusRunning {
		if owner.RecoveryKind == sandboxstate.SandboxRecoveryKindSnapshot ||
			(owner.Status == sandboxstate.SandboxStatusStopped && owner.RecoveryKind == sandboxstate.SandboxRecoveryKindUnset) {
			return nil, sandboxrecords.NewRecords(s.db).DeferChatRelease(ctx, owner.ID, row.ChatID)
		}
		return nil, nil
	}
	_, unpin, err := s.holdWorkspace(ctx, owner.ID, false)
	if err != nil {
		return nil, err
	}
	fresh, err := s.chatLocation(row)
	if err != nil || fresh.Name != owner.Name || fresh.Status != sandboxstate.SandboxStatusRunning {
		unpin()
		if err != nil {
			return nil, err
		}
		return nil, errors.New("resident changed during chat release")
	}
	return unpin, nil
}

// Running guests can be rediscovered after a provider resume outside the
// controller. Retry their deferred releases independently of incoming turns.
// The cold restore path still requires cleanup before publishing the guest.
func (s *Service) retryChatReleases(ctx context.Context, row *sandboxrecord.Resident) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	unlock, err := s.lockSandboxRecovery(ctx, row.ID)
	if err != nil {
		return
	}
	_, release, err := s.holdWorkspace(ctx, row.ID, false)
	unlock()
	if err != nil {
		return
	}
	defer release()
	current, err := s.Get(row.ID)
	if err != nil || current.Status != sandboxstate.SandboxStatusRunning || current.CleanupPending ||
		current.Name != row.Name || len(current.PendingChatReleases) == 0 {
		return
	}
	sb, err := s.conversationHandle(ctx, row.ID)
	if err == nil {
		err = s.releaseClosedChats(ctx, current, sb)
	}
	if err != nil {
		log.Warn().Err(err).Uint("sandbox", row.ID).Msg("defer unfinished chat releases")
	}
}

func (s *Service) releaseClosedChats(ctx context.Context, row *sandboxrecord.Resident, sb *gateway.Sandbox) error {
	if len(row.PendingChatReleases) == 0 {
		return nil
	}
	var released []string
	var failed error
	for _, chatID := range row.PendingChatReleases {
		if err := sb.CloseChat(ctx, chatID); err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		released = append(released, chatID)
	}
	if len(released) == 0 {
		return failed
	}
	return errors.Join(failed, sandboxrecords.NewRecords(s.db).ConfirmChatReleases(ctx, row.ID, released))
}

// ConfirmTurn cannot bind, wake or start a chat. A failed exchange detaches
// only its own socket. The next attempt checks the same operation through
// the current Gateway route without acquiring a prompt or model slot.
func (s *Service) ConfirmTurn(ctx context.Context, row conversationapi.ChatBinding, agent agentapi.Agent, reply string, position int) error {
	unlock, err := s.lockChat(ctx, row.ID)
	if err != nil {
		return err
	}
	defer unlock()
	_, epoch := gateway.ExecutionIdentity(ctx)
	s.mu.Lock()
	b := s.chats[row.ID]
	live := b != nil && b.epoch == epoch && !b.busy && b.client.ChatID() == row.ChatID
	s.mu.Unlock()
	if live {
		err := b.client.ConfirmTurn(ctx, reply, position)
		if err != nil {
			s.detachSession(row.ID, b.client)
		}
		return err
	}
	sb, err := s.authorizedChat(ctx, row, agent, false)
	if err != nil {
		return err
	}
	return sb.ACP().WithChatID(row.ChatID).ConfirmTurn(ctx, reply, position)
}
