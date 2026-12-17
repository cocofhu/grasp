package soloflow

import (
	"context"
	"net/http"
	"time"

	"github.com/cocofhu/grasp/internal/acpchunk"
	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/chatcmd"
	"github.com/cocofhu/grasp/internal/chatsession"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	soloapi "github.com/cocofhu/grasp/internal/solo/api"
)

// PendingSurface identifies Solo's persisted queues across process restarts.
const PendingSurface = soloapi.PendingTurnSurface

const (
	queueCapacity = 16
	streamBuffer  = 4096
)

// Turn is the persisted payload of one waiting Solo turn.
type Turn struct {
	ID                string
	ClientMessageID   string `json:",omitempty"`
	Text              string
	Images            []models.PromptImage
	Annotations       []models.ReactAnnotation  `json:",omitempty"`
	PreviewShared     bool                      `json:",omitempty"`
	Command           chatcmd.Command           `json:",omitzero"`
	Workflow          *models.WorkflowTurnScope `json:",omitempty"`
	Instruction       string                    `json:",omitempty"`
	InstructionImages []models.PromptImage      `json:",omitempty"`
	WorkflowCaps      *models.AgentCapabilities `json:",omitempty"`
	WorkflowLang      lang.Tag                  `json:",omitempty"`
	AllowCompletion   bool                      `json:",omitempty"`
	// RecoveredAt marks a claimed workflow input that must attach without sending.
	RecoveredAt time.Time `json:"-"`
	// References were validated at send time; Solo anchors are pinned when
	// the turn begins.
	References []models.MessageReference `json:",omitempty"`
	// SteerTargetID marks delivery to an active turn whose outcome might
	// be unknown after a crash. Only the pending payload carries this copy.
	SteerTargetID string `json:",omitempty"`
}

// joinsRunningTurn reports whether the turn is plain input the running turn
// can take as is. Commands, references and preview picks are rendered and
// recorded per turn, so they run as a turn of their own.
func (q *Turn) joinsRunningTurn() bool {
	return q.Command.Name == "" && q.Instruction == "" && len(q.InstructionImages) == 0 && len(q.References) == 0 && len(q.Annotations) == 0 && !q.PreviewShared
}

// QueueHooks access the live chat and resident used by the original session.
type QueueHooks struct {
	Execute     func(context.Context, *Turn) (bool, error)
	Publish     func(string, map[string]any)
	BeforeTurn  func(*Turn, <-chan struct{})
	CancelTurn  func()
	SteerTarget func() (sandboxID uint, running bool)
	Backend     func() any
	Workflow    *chatsession.WorkflowTurns
	DeferSteer  func(sessionID, id string, recovery SteerRecovery)
}

// NewQueue builds the single FIFO and replay stream for a Solo session.
func NewQueue(id string, language lang.Tag, pending *chatsession.PendingStore, hooks QueueHooks) (*chatsession.Session[*Turn], *chatsession.Stream) {
	stream := chatsession.NewFoldingStream(streamBuffer, acpchunk.Folder{})
	cfg := chatsession.Config[*Turn]{
		Capacity: queueCapacity,
		Full:     apperr.New(http.StatusConflict, apperr.SoloQueueFull, "the Solo session queue is full; wait a moment", nil),
		Language: language,
		View: func(q *Turn) chatsession.ItemView {
			return chatsession.ItemView{ID: q.ID, ClientMessageID: q.ClientMessageID, Text: q.Text, Images: q.Images, Annotations: q.Annotations, References: q.References}
		},
		Execute: hooks.Execute,
		Publish: hooks.Publish,
		Persist: chatsession.Persister(pending, PendingSurface, id, func(q *Turn) string { return q.ID }),
		TurnBeginExtra: func(q *Turn) map[string]any {
			return map[string]any{"userMsgId": q.ID}
		},
		BeforeTurn: hooks.BeforeTurn,
		CancelTurn: hooks.CancelTurn,
		SteerTurn: func(ctx context.Context, active, q *Turn, claim func(*Turn) bool) chatsession.SteerResult {
			sid, running := hooks.SteerTarget()
			// A turn still preparing has not reached the agent yet.
			if !running {
				return chatsession.SteerDeferred
			}
			if !q.joinsRunningTurn() {
				return chatsession.SteerRejected
			}
			if hooks.Workflow != nil {
				return steerWorkflowTurn(ctx, hooks, id, active, q, func() chatsession.SteerResult {
					return SteerSandboxTurn(ctx, hooks.Backend(), sid, q.Text, q.Images)
				})
			}
			return steerSandboxTurn(ctx, hooks.Backend(), sid, q.Text, q.Images, func() bool {
				marked := *q
				marked.SteerTargetID = active.ID
				return claim(&marked)
			})
		},
	}
	if hooks.Workflow != nil {
		bindWorkflowQueue(id, hooks.Workflow, &cfg)
	}
	return chatsession.New(cfg), stream
}
