package session

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/rs/zerolog/log"
	"gorm.io/gorm"

	conversationops "github.com/cocofhu/grasp/plugins/agent-loop/execution"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/references"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/selection"
	"github.com/cocofhu/grasp/plugins/agent-loop/history"
	"github.com/cocofhu/grasp/plugins/agent-loop/internal/acpchunk"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	modelcatalog "github.com/cocofhu/grasp/plugins/agent/modelconfig/api/catalog"
	conversationcodes "github.com/cocofhu/grasp/plugins/conversation/api/errcodes"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/workspaceowner"
	"github.com/cocofhu/grasp/plugins/identity/usage/api/tokens"
	repositoryapi "github.com/cocofhu/grasp/plugins/projects/repositories/api"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	projectapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	"github.com/cocofhu/grasp/plugins/sandbox/runtime"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

const (
	// conversationPrepareTimeout bounds waiting for a cold sandbox (image pull + clone).
	conversationPrepareTimeout = 20 * time.Minute
	conversationWakeAttempts   = 3
)

// conversationWakeRetryDelay separates wake attempts of one turn; tests shrink it.
var conversationWakeRetryDelay = 3 * time.Second

type conversationChatter interface {
	ChatWithTimeout(ctx context.Context, id uint, text string, images []blob.PromptImage, timeout time.Duration, execution *messageapi.ChatExecution, onEvent func(json.RawMessage)) (*tokens.TokenUsage, tokens.TokenUsageByModel, error)
	Cancel(id uint)
}

type conversationAgentCatalog interface {
	Get(name string) (agentapi.Agent, bool)
	Effective(agentapi.Agent) agentapi.Agent
}

// Service runs one Agent and a FIFO of turns per session. A project
// shares its sandbox across workspaces, each with its own repository selection.
type Service struct {
	checkMembership     func(context.Context, string) error
	queueStore          *turnqueue.PendingStore
	fileDeliveryReplies conversationapi.FileDeliveryReplies
	projects            projectapi.Service
	env                 sandboxops.ProjectRuntime
	conversationRows
	blobs blob.Store

	sbx          ConversationResidents
	agents       conversationAgentCatalog
	repositories repositoryapi.Repositories
	chat         conversationChatter
	runtime      *conversationops.Runtime[conversationChat]
	releasing    sync.Map // concurrent user and recovery attempts, keyed by session ID

	References *references.Service
	selection  selection.Resolver

	// mu guards the runtime chat registry and paused sandbox notifications.
	mu              sync.Mutex
	pausedSandboxes map[uint]bool
}

type conversationChat struct {
	svc      *Service
	id       string
	sess     *turnqueue.Session[*conversationTurn]
	stream   *turnqueue.Stream
	observer *conversationops.QueueObserver
	// Serialize reading and publishing saved settings so concurrent viewers
	// cannot receive an older selection after a newer one.
	settingsMu sync.Mutex

	// mu guards the running turn's live state below: reset when a turn
	// begins, filled by execute and onAcp, cleared by the turn-end publish,
	// and read by Subscribe and the preview readers.
	mu                        sync.Mutex
	phase                     ConversationPhase
	sandboxID                 uint
	turnID                    string
	acpPosition, acpPublished int
	acpPending                []json.RawMessage
	acpMu                     sync.Mutex
	reply                     gateway.Reply
	events                    acpchunk.EventLog
	execution                 *messageapi.ChatExecution
}

type conversationTurn = conversationops.Turn

// Option supplies optional assembly inputs before any worker is started.
type Option func(*Service)

func WithMembershipCheck(check func(context.Context, string) error) Option {
	return func(s *Service) { s.checkMembership = check }
}

func (s *Service) authorize(ctx context.Context, user string) error {
	if s.checkMembership == nil {
		return nil
	}
	return s.checkMembership(ctx, user)
}

// WithReferences shares the project's reference resolver with the selected sources.
func WithReferences(refs *references.Service) Option {
	return func(s *Service) { s.References = refs }
}

// WithChatter selects a chat backend before constructing the turn workers.
func WithChatter(chat conversationChatter) Option {
	return func(s *Service) { s.chat = chat }
}

// WithFileDeliveryReplies shares the Conversation reply writer with MCP interactions.
func WithFileDeliveryReplies(replies conversationapi.FileDeliveryReplies) Option {
	return func(s *Service) { s.fileDeliveryReplies = replies }
}

func WithQueueStore(store *turnqueue.PendingStore) Option {
	return func(s *Service) { s.queueStore = store }
}

// New builds the service. sbx may be nil in tests that only touch
// persistence.
func New(db *gorm.DB, sbx ConversationResidents, agents conversationAgentCatalog, repositories repositoryapi.Repositories, opts ...Option) *Service {
	s := &Service{
		conversationRows: newConversationRows(db), sbx: sbx, agents: agents, repositories: repositories,
		pausedSandboxes: map[uint]bool{},
	}
	s.selection = selection.Resolver{Catalog: modelcatalog.NewSelection(db), Agents: agents}
	if sbx != nil {
		s.selection.Effective = sbx.EffectiveAgent
		s.selection.Live = func(ctx context.Context, sandboxID uint, chatID string) (string, []string, error) {
			state, err := sbx.ChatModelSettings(gateway.WithChatID(ctx, chatID), sandboxID)
			if err != nil {
				return "", nil, err
			}
			return state.Selected, state.ReasoningEfforts, nil
		}
	}
	for _, apply := range opts {
		apply(s)
	}
	if s.References == nil {
		var token references.TokenLookup
		if sbx != nil {
			token = func(repos []reporef.SessionRepo, owner, repo string) string {
				return runtime.GitHubReferenceToken(sbx.GitCredentialResolver(), sbx.RepositoryCommitLookup(), repos, owner, repo)
			}
		}
		s.References = references.New(s.Records, repositories, token, history.ReferenceInstructions)
	}
	if s.queueStore == nil {
		s.queueStore = turnqueue.NewPendingStore(db)
	}
	s.runtime = s.newConversationRuntime()
	if sbx != nil {
		sbx.SetConversationSandboxDestroyHook(s.onSandboxGone)
		sbx.SetConversationSandboxRecoveredHook(s.onSandboxRecovered)
		sbx.SetConversationSandboxPausedHook(s.onSandboxPaused)
		sbx.SetConversationBusyLookup(func(id uint) bool {
			ids, err := s.SessionsUsingSandbox(id)
			if err != nil {
				return true
			}
			for _, sessionID := range ids {
				if c := s.lookup(sessionID); c != nil {
					snapshot := c.sess.Snapshot()
					if snapshot.Busy || snapshot.Waiting > 0 {
						return true
					}
				}
				if s.runtime.Deferred(sessionID) {
					return true
				}
			}
			pending, err := s.runtime.PendingStore().HasAnyPending(ids)
			return pending || err != nil
		})
	}
	return s
}

// SetBlobStore wires attachment externalization for Conversation turns.
func (s *Service) SetBlobStore(store blob.Store) {
	s.blobs = store
	s.collectAttachments()
}

func (s *Service) collectAttachments() {
	if s.blobs == nil || s.Records == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err := s.CollectAttachments(ctx, func(name string) error {
		ref, err := blob.ParseRef(name)
		if err != nil {
			return err
		}
		return s.blobs.Delete(ctx, ref)
	})
	if err != nil {
		log.Warn().Err(err).Msg("conversation: could not reclaim retired attachments")
	}
}

// ActiveRepositorySessionCount counts active Conversations with this repository.
func (s *Service) ActiveRepositorySessionCount(ctx context.Context, id string) (int, error) {
	active, err := workspaceowner.ActiveRepositorySessions(s.db.WithContext(ctx), id)
	return len(active), err
}

// sessionSandboxRunning verifies the project binding before allowing live access.
// A session keeps its stored artifacts even when its guest has been removed.
func (s *Service) sessionSandboxRunning(row *conversationapi.Session) (bool, error) {
	if row.SandboxID == 0 {
		return false, nil
	}
	resident, err := s.residentRecords.Get(row.SandboxID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !resident.OwnedBy(row.UserID) || resident.ProjectID != row.ProjectID {
		return false, conversationErr(http.StatusNotFound, conversationcodes.SessionNotFound, "session resource unavailable")
	}
	return !resident.CleanupPending && resident.Status == sandboxstate.SandboxStatusRunning, nil
}

func (s *Service) SetProjects(projects projectapi.Service, env sandboxops.ProjectRuntime) {
	s.projects, s.env = projects, env
}

// Delete removes a closed or failed session and its history.
func (s *Service) Delete(ctx context.Context, id, user string) error {
	row, err := s.Require(id, user)
	if err != nil {
		return err
	}
	if row.Status == sessionstate.Starting || row.Status == sessionstate.Running || row.Status == sessionstate.Closing {
		return conversationErr(http.StatusConflict, conversationcodes.SessionCloseRequired, "close the session before deleting it")
	}
	if err := s.checkSessionsIdle(ctx, []string{id}); err != nil {
		return err
	}
	if err := s.deleteSessionRows(ctx, row); err != nil {
		return err
	}
	s.runtime.Forget(id)
	s.collectAttachments()
	return nil
}

// ActiveCount reports sessions with a running or queued turn (maintenance).
func (s *Service) ActiveCount() int {
	return s.runtime.ActiveCount()
}
