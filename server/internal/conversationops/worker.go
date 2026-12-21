package conversationops

import (
	"context"
	"net/http"
	"time"

	"github.com/cocofhu/grasp/internal/acpchunk"
	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/chatcmd"
	conversationturn "github.com/cocofhu/grasp/internal/conversation/api/turn"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/turnqueue"
)

const (
	queueCapacity = 16
	streamBuffer  = 4096
)

// Turn is the persisted payload of one waiting Conversation turn.
type Turn struct {
	// Admission identifies the session version seen by the original sender.
	Admission      *AdmissionBinding           `json:"-"`
	CheckAdmission func(context.Context) error `json:"-"`
	// InlineSteer identifies the original admission and delivery attempt.
	InlineSteer bool `json:",omitempty"`
	// InternalReceiptID correlates a single inline steer when the caller
	// omitted its own key. It never appears as a client ID in queue events.
	InternalReceiptID string `json:",omitempty"`
	// Another controller admitted this request while this one was preparing.
	ReceiptReplay  bool   `json:"-"`
	Claim          string `json:",omitempty"`
	CancelOnResume bool   `json:",omitempty"`
	// An ordinary input can be persisted before its sandbox is ready.
	// Only this explicit marker authorizes restarting its preparation.
	Preparing bool `json:",omitempty"`
	// Check the prior worker's transcript after taking ownership.
	RecoverInput bool `json:"-"`
	// Keep a restored active operation identifiable even across a second
	// restart while the worker is still taking the item out of the queue.
	ResumeStartedAt time.Time `json:",omitzero"`
	// The ACP event log can replay text, but MCP asks are submitted separately.
	PendingQuestions []models.ReactQuestion `json:",omitempty"`
	PendingForms     []models.ReactForm     `json:",omitempty"`
	// Checkpoint a completed response if its transcript transaction fails.
	// Recovery then needs no live guest or second prompt.
	PendingResult   *conversationturn.TurnResult `json:",omitempty"`
	RequestDigest   string                       `json:",omitempty"`
	ID              string
	ClientMessageID string `json:",omitempty"`
	Text            string
	Images          []models.PromptImage
	Annotations     []models.ReactAnnotation `json:",omitempty"`
	PreviewShared   bool                     `json:",omitempty"`
	Command         chatcmd.Command          `json:",omitzero"`
	// References were validated at send time; Conversation anchors are pinned when
	// the turn begins.
	References []models.MessageReference `json:",omitempty"`
	// SteerTargetID marks delivery to an active turn whose outcome might
	// be unknown after a crash. Only the pending payload carries this copy.
	SteerTargetID string `json:",omitempty"`
	// A handoff commits the user row with its queue entry, before dispatch.
	// A non-nil pointer also identifies the initial empty context on restore.
	HandoffContextID *string `json:",omitempty"`
}

// ResumingTurn protects an already dispatched prompt or saved result while
// the replacement queue is starting. Other claims are still withdrawable.
func (q *Turn) ResumingTurn() bool {
	return !q.ResumeStartedAt.IsZero() || q.PendingResult != nil
}

// Dispatched returns the checkpoint to publish before a prompt may leave
// this controller. Neither an ordinary turn nor a handoff can replay it.
func (q Turn) Dispatched() Turn {
	q.Preparing, q.RecoverInput, q.HandoffContextID = false, false, nil
	return q
}

// joinsRunningTurn reports whether the turn is plain input the running turn
// can take as is. A recorded handoff, commands, references and preview picks
// each need a turn of their own.
func (q *Turn) joinsRunningTurn() bool {
	return !q.CancelOnResume && q.HandoffContextID == nil && q.Command.Name == "" &&
		len(q.References) == 0 && len(q.Annotations) == 0 && !q.PreviewShared
}

// Check the proposed promotion under the enqueue lock, before either the
// pending item or its receipt can commit. A rejected steer must never run.
func (q *Turn) checkAdmissionOrder(_ *Turn, _ bool, pending []*Turn) error {
	if !q.InlineSteer {
		return nil
	}
	return validateTurnOrder(append([]*Turn{q}, pending...))
}

// The recorded first prompt must stay ahead of later inputs until it starts
// or is withdrawn. Other waiters can still change places.
func validateTurnOrder(items []*Turn) error {
	for i, item := range items {
		if i > 0 && (item.ResumingTurn() || item.CancelOnResume) {
			return recoveringTurn()
		}
		if i > 0 && item.HandoffContextID != nil {
			return apperr.New(http.StatusConflict, apperr.RequestConflict, "the queued handoff must remain first", nil)
		}
	}
	return nil
}

// QueueHooks access the live chat and resident used by the original session.
type QueueHooks struct {
	CheckAdmission func(context.Context, AdmissionBinding) error
	BeforeCancel   func(*Turn) error
	Execute        func(context.Context, *Turn) (bool, error)
	Publish        func(string, map[string]any)
	BeforeTurn     func(*Turn, <-chan struct{})
	CancelTurn     func()
	SteerTarget    func() (sandboxID uint, running bool)
	Steer          func(context.Context, uint, string, *Turn, func() bool) turnqueue.SteerResult
}

func turnView(q *Turn) turnqueue.ItemView {
	return turnqueue.ItemView{ID: q.ID, ClientMessageID: q.ClientMessageID, Text: q.Text, Images: q.Images, Annotations: q.Annotations, References: q.References}
}

// NewQueue builds the single FIFO and replay stream for a Conversation.
func NewQueue(id string, language lang.Tag, pending *turnqueue.PendingStore, hooks QueueHooks) (*turnqueue.Session[*Turn], *turnqueue.Stream) {
	stream := turnqueue.NewFoldingStream(streamBuffer, acpchunk.Folder{})
	pending = pending.Fenced()
	cfg := turnqueue.Config[*Turn]{
		ExpectSnapshot:  pending.Expect,
		DecodeAdmission: hooks.decodeAdmission,
		Capacity:        queueCapacity,
		Full:            apperr.New(http.StatusConflict, apperr.ConversationQueueFull, "the Conversation queue is full; wait a moment", nil),
		Language:        language,
		View:            turnView,
		Execute:         hooks.Execute,
		Publish:         hooks.Publish,
		Persist:         turnqueue.Persister(pending, id, func(q *Turn) string { return q.ID }),
		ValidateOrder:   validateTurnOrder,
		ValidateRemoval: func(q *Turn) error {
			if q.ResumingTurn() {
				return recoveringTurn()
			}
			return nil
		},
		MarkCancel: func(q *Turn) (*Turn, bool) {
			// A dispatched prompt can lose its first cancellation acknowledgement.
			// A takeover must observe and cancel that same operation.
			if q.CancelOnResume || q.PendingResult != nil || q.HandoffContextID != nil || q.Command.ChangesContext() {
				return q, false
			}
			marked := *q
			marked.CancelOnResume = true
			return &marked, true
		},
		BeforeCancel: func(active *Turn, pending []*Turn) error {
			for _, q := range pending {
				if q.ResumingTurn() {
					return recoveringTurn()
				}
			}
			if active != nil && hooks.BeforeCancel != nil {
				return hooks.BeforeCancel(active)
			}
			return nil
		},
		TurnBeginExtra: func(q *Turn) map[string]any {
			return map[string]any{"userMsgId": q.ID}
		},
		RecordJoined: func(q *Turn) {
			if q.InlineSteer {
				key, _ := q.ReceiptKey()
				pending.RecordJoined(key, q.ID)
			}
		},
		BeforeTurn: hooks.BeforeTurn,
		CancelTurn: hooks.CancelTurn,
		SteerTurn: func(ctx context.Context, active, q *Turn, claim func(*Turn) bool) turnqueue.SteerResult {
			sid, running := hooks.SteerTarget()
			// A turn still preparing has not reached the agent yet.
			if !running {
				return turnqueue.SteerDeferred
			}
			if hooks.Steer == nil || !q.joinsRunningTurn() {
				return turnqueue.SteerRejected
			}
			return hooks.Steer(ctx, sid, active.ID, q, func() bool {
				marked := *q
				marked.SteerTargetID = active.ID
				return claim(&marked)
			})
		},
	}
	var queue *turnqueue.Session[*Turn]
	claims := pending.Claims()
	cfg.HoldActive = func(q *Turn) (func(bool), error) {
		release := func(bool) {}
		if claims != nil && q.Claim != "" {
			var err error
			release, err = claims.HoldClaim(q.Claim)
			if err != nil {
				return nil, err
			}
		}
		stop := queue.ServeEdits(pending, id, q.Claim, func(item *Turn) string { return item.Claim })
		return func(retire bool) { stop(); release(retire) }, nil
	}
	queue = turnqueue.New(cfg)
	return queue, stream
}

// AdmissionGuard runs before the FIFO and receipt are written.
func (q *Turn) AdmissionGuard() func(context.Context) error { return q.CheckAdmission }

// ReceiptKey identifies the same admission on the submitting and owning servers.
func (q *Turn) ReceiptKey() (string, string) {
	if q.ClientMessageID != "" {
		return q.ClientMessageID, q.RequestDigest
	}
	return q.InternalReceiptID, q.RequestDigest
}

// StartsInlineSteer identifies a steer that the pump is starting as its own turn.
func (q *Turn) StartsInlineSteer() bool { return q.InlineSteer && q.SteerTargetID == "" }
