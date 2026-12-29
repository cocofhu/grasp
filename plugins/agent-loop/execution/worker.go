package conversationops

import (
	"context"
	"errors"
	"net/http"
	"time"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/agent-loop/chatcmd"
	"github.com/cocofhu/grasp/plugins/agent-loop/internal/acpchunk"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	conversationturn "github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

const (
	queueCapacity = 16
	streamBuffer  = 4096
)

// Turn is the persisted payload of one waiting Conversation turn.
type Turn struct {
	// Sender is set from the authenticated project member before forwarding.
	Sender string `json:",omitempty"`
	// Admission identifies the session version seen by the original sender.
	Admission      *AdmissionBinding           `json:"-"`
	CheckAdmission func(context.Context) error `json:"-"`
	// The inline delivery attempt ends with the activation that admitted it.
	AdmissionClaim string `json:"-"`
	// Preserve the caller's scope through restarts and forwarded admissions.
	Embedded bool `json:",omitempty"`
	// An embedded steer must wait for its own turn if the active worker
	// was granted project discovery or handoff, even after controller takeover.
	HandoffDiscovery bool `json:",omitempty"`
	// InlineSteer identifies the original admission and delivery attempt.
	InlineSteer bool `json:",omitempty"`
	// Another controller admitted this request while this one was preparing.
	ReceiptReplay  bool   `json:"-"`
	Claim          string `json:",omitempty"`
	CancelOnResume bool   `json:",omitempty"`
	// An ordinary input can be persisted before its sandbox is ready.
	// Only this explicit marker authorizes restarting its preparation.
	Preparing bool `json:",omitempty"`
	// Check the prior worker's transcript after taking ownership.
	RecoverInput bool `json:"-"`
	// A successor must only deliver the already committed receipt.
	ConfirmOnly bool `json:",omitempty"`
	// Keep a restored active operation identifiable even across a second
	// restart while the worker is still taking the item out of the queue.
	WorkerChatID     string                 `json:",omitempty"`
	RuntimeBinding   string                 `json:",omitempty"`
	WorkerGeneration string                 `json:",omitempty"`
	Execution        *message.ChatExecution `json:",omitempty"`
	ResumeStartedAt  time.Time              `json:",omitzero"`
	// The ACP event log can replay text, but MCP asks are submitted separately.
	// Checkpoint a completed response if its transcript transaction fails.
	// Recovery then needs no live guest or second prompt.
	PendingResult   *conversationturn.TurnResult `json:",omitempty"`
	RequestDigest   string                       `json:",omitempty"`
	ID              string
	ClientMessageID string `json:",omitempty"`
	Text            string
	Images          []blob.PromptImage
	Annotations     []message.ReactAnnotation `json:",omitempty"`
	Command         chatcmd.Command           `json:",omitzero"`
	// References were validated at send time; Conversation anchors are pinned when
	// the turn begins.
	References []chatref.Reference `json:",omitempty"`
	// SteerTargetID marks delivery to an active turn whose outcome might
	// be unknown after a crash. Only the pending payload carries this copy.
	SteerTargetID string `json:",omitempty"`
	// QueuedFor identifies a declined steer that should run normally.
	// Its progress badge expires as soon as that active turn changes.
	QueuedFor string `json:",omitempty"`
	// Only the persisted queue decoder can supply an already recorded input.
	recordedContext *string
}

// ResumingTurn protects an already dispatched prompt or saved result while
// the replacement queue is starting. Other claims are still withdrawable.
func (q *Turn) ResumingTurn() bool {
	return q.ConfirmOnly || !q.ResumeStartedAt.IsZero() || q.PendingResult != nil
}

// A native command becomes observable once its exact worker is checkpointed.
func (q *Turn) localContextCommand() bool {
	return q.Command.ChangesContext() && (q.Command.Name != chatcmd.Compact || q.WorkerGeneration == "")
}

// Dispatched returns the checkpoint to publish before a prompt may leave
// this controller. A recovered worker must not replay it.
func (q Turn) Dispatched() Turn {
	q.Preparing, q.RecoverInput, q.recordedContext = false, false, nil
	return q
}

// joinsRunningTurn reports whether the turn is plain input the running turn
// can take as is. Recorded inputs, commands, references and preview picks
// each need a turn of their own.
func (q *Turn) joinsRunningTurn() bool {
	return !q.CancelOnResume && q.recordedContext == nil && q.Command.Name == "" &&
		len(q.References) == 0 && len(q.Annotations) == 0
}

// Check the proposed promotion under the enqueue lock, before either the
// pending item or its receipt can commit. A rejected steer must never run.
func (q *Turn) checkAdmissionOrder(active *Turn, hasActive bool, pending []*Turn) error {
	if !q.InlineSteer {
		return nil
	}
	if hasActive {
		q.AdmissionClaim = active.Claim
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
		if i > 0 && item.recordedContext != nil {
			return apperr.New(http.StatusConflict, apperr.RequestConflict, "the queued handoff must remain first", nil)
		}
	}
	return nil
}

// QueueHooks access the live chat and resident used by the original session.
type QueueHooks struct {
	CheckForwardedHandoff func(*HandoffAdmission) error
	CheckAdmission        func(context.Context, AdmissionBinding, *Turn) error
	BeforeCancel          func(*Turn) error
	Execute               func(context.Context, *Turn) (bool, error)
	Publish               func(string, map[string]any)
	BeforeTurn            func(*Turn, <-chan struct{})
	SteerTarget           func() (sandboxID uint, running bool)
	Steer                 func(context.Context, uint, string, *Turn, func() bool) turnqueue.SteerResult
}

func turnView(q *Turn) turnqueue.ItemView {
	return turnqueue.ItemView{Sender: q.Sender, ID: q.ID, ClientMessageID: q.ClientMessageID, Text: q.Text, Images: q.Images, Annotations: q.Annotations, References: q.References}
}

// NewQueue builds the single FIFO and replay stream for a Conversation.
func NewQueue(id string, pending *turnqueue.PendingStore, hooks QueueHooks) (*turnqueue.Session[*Turn], *turnqueue.Stream) {
	stream := turnqueue.NewFoldingStream(streamBuffer, acpchunk.Folder{})
	pending = pending.Fenced()
	stream.Bind(pending, id)
	cfg := turnqueue.Config[*Turn]{
		ExpectSnapshot:  pending.Expect,
		DecodeAdmission: hooks.decodeAdmission,
		Capacity:        queueCapacity,

		View:          turnView,
		Execute:       hooks.Execute,
		Publish:       hooks.Publish,
		Persist:       turnqueue.Persister(pending, id, func(q *Turn) string { return q.ID }),
		ValidateOrder: validateTurnOrder,
		ValidateRemoval: func(q *Turn) error {
			if q.ResumingTurn() {
				return recoveringTurn()
			}
			return nil
		},
		MarkCancel: func(q *Turn) (*Turn, bool) {
			// A dispatched prompt can lose its first cancellation acknowledgement.
			// A takeover must observe and cancel that same operation.
			if q.CancelOnResume || q.ConfirmOnly || q.PendingResult != nil || q.recordedContext != nil || q.localContextCommand() {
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
		SteerHandback: func(active, q *Turn, queued bool) *Turn {
			next := *q
			next.QueuedFor = ""
			if queued {
				next.QueuedFor = active.ID
			}
			return &next
		},
		RecordJoined: func(q *Turn) {
			if q.InlineSteer {
				pending.RecordJoined(q.ClientMessageID, q.ID)
			}
		},
		BeforeTurn: hooks.BeforeTurn,
		SteerTurn: func(ctx context.Context, active, q *Turn, claim func(*Turn) bool) turnqueue.SteerResult {
			sid, running := hooks.SteerTarget()
			// A turn still preparing has not reached the agent yet.
			if !running || active.Command.ChangesContext() {
				return turnqueue.SteerDeferred
			}
			// A drawer prompt cannot borrow an owner's active turn grant.
			if q.Embedded && active.HandoffDiscovery {
				return turnqueue.SteerDeferred
			}
			if hooks.Steer == nil || !q.joinsRunningTurn() {
				return turnqueue.SteerRejected
			}
			return hooks.Steer(ctx, sid, active.ID, q, func() bool {
				marked := *q
				marked.SteerTargetID, marked.QueuedFor = active.ID, ""
				return claim(&marked)
			})
		},
	}
	if pending == nil {
		return turnqueue.New(cfg), stream
	}
	var queue *turnqueue.Session[*Turn]

	cfg.CheckSnapshot = func() (bool, error) { return pending.CheckExpected(id) }
	cfg.HoldActive = func(q *Turn) (func(bool), error) {
		if q.Claim == "" {
			return nil, errors.New("cannot activate a durable turn without an ownership claim")
		}
		return queue.WatchExecution(pending, id, q.Claim, func(item *Turn) string { return item.Claim }), nil
	}
	queue = turnqueue.New(cfg)
	return queue, stream
}

// AdmissionGuard runs before the FIFO and receipt are written.
func (q *Turn) AdmissionGuard() func(context.Context) error { return q.CheckAdmission }

// AdmissionFields mirrors the external fields on the queued user row.
func (q *Turn) AdmissionFields() (string, []any) {
	return q.Text, []any{q.Images, q.Annotations}
}

// ReceiptKey attaches the admission key only to direct user submissions.
func (q *Turn) ReceiptKey() (string, string) {
	return q.ClientMessageID, q.RequestDigest
}

// StartsInlineSteer identifies a steer that the pump is starting as its own turn.
func (q *Turn) StartsInlineSteer() bool { return q.InlineSteer && q.SteerTargetID == "" }
