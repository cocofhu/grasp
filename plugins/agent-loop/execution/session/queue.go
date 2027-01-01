package session

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	conversationops "github.com/cocofhu/grasp/plugins/agent-loop/execution"
	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	"github.com/cocofhu/grasp/plugins/agent-loop/internal/acpchunk"
	conversationcodes "github.com/cocofhu/grasp/plugins/conversation/api/errcodes"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	conversationturn "github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

func (s *Service) newConversationRuntime(queues *turnqueue.PendingStore, interrupted turnqueue.InterruptedTurns) *conversationops.Runtime[conversationChat] {
	ports := conversationops.RuntimePorts[conversationChat]{
		NewChat:       s.newChat,
		QueueOf:       func(c *conversationChat) *turnqueue.Session[*conversationTurn] { return c.sess },
		ChatReady:     func() bool { return s.backend != nil },
		DiscardImages: func(original, stored []blob.PromptImage) { blob.DiscardIngested(s.blobs, original, stored) },
		IngestImages: func(ctx context.Context, images []blob.PromptImage) ([]blob.PromptImage, error) {
			return blob.IngestPromptImages(ctx, s.blobs, images)
		},
		LoadSession: func(id string) (conversationops.RestoreTarget, error) {
			row, err := s.Load(id)
			if err != nil {
				return conversationops.RestoreTarget{}, err
			}
			return conversationops.RestoreTarget{Status: row.Status, SandboxID: row.SandboxID}, nil
		},
		SessionIDs: func(id uint) []string {
			ids, _ := s.SessionsUsingSandbox(id)
			return ids
		},
		Settle: interrupted.SettleOwnedTurn,
		CommitInterrupted: func(id string, turn *conversationTurn) error {
			result := *turn.PendingResult
			result.Claim = turn.Claim
			return interrupted.SaveTurnResult(id, turn.ID, turn.ResumeStartedAt, result, s.deliveredTurnFiles)
		},
		HasFinalReply: s.hasFinalReply,
		ResumeStart:   s.UnfinishedTurnStart,
		CanResume:     func() bool { return s.backend != nil && s.backend.CanResume() },
	}
	if s.sbx != nil {
		ports.SandboxState = func(id uint) (sandboxstate.SandboxStatus, error) {
			row, err := s.sbx.Get(id)
			if err != nil {
				var status sandboxstate.SandboxStatus
				return status, err
			}
			return row.Status, nil
		}
	}
	pending := queues.WithDiscard(s.StopDiscardedInputs).WithJoined(s.DeleteQueuedUsers)
	return conversationops.NewRuntime(&s.mu, pending, ports)
}

// StopQueueEdits drains remote queue mutations without cancelling Agent turns.
func (s *Service) StopQueueEdits() {
	s.runtime.PendingStore().StopEdits()
}

func (s *Service) lookup(id string) *conversationChat {
	return s.runtime.Lookup(id)
}

// RestoreQueuedTurns restores previously unfinished turns once the sandbox hooks are wired.
func (s *Service) RestoreQueuedTurns() {
	s.runtime.RestoreQueuedTurns()
}

func (s *Service) retryDeferredRestores(sandboxID uint) {
	s.runtime.RetryDeferredRestores(sandboxID)
}

func (s *Service) clearDeferredQueue(id string) {
	_ = s.runtime.ClearDeferred(id) // Closed sessions retry cleanup at recovery.
}

func (s *Service) beforeCancel(id string, q *conversationTurn) error {
	if q.PendingResult != nil {
		return nil
	}
	if !q.ResumeStartedAt.IsZero() {
		// A closing chat releases the entire binding. A detached observer
		// can stop without waiting for another guest connection.
		if binding, err := s.ChatBinding(context.Background(), id); err == nil && binding.Closing {
			return nil
		}
		if !s.env.ObservingTurn(id, q.ID) {
			return apperr.New(http.StatusServiceUnavailable, conversationcodes.SessionRecovering, "waiting to reconnect to the active turn", nil)
		}
		return nil
	}
	if _, recorded := q.RecordedInput(); !recorded {
		return nil
	}
	if err := s.StopPreparingInput(id, q.ID, q.Claim); err != nil {
		if errors.Is(err, turnqueue.ErrQueueReplaced) {
			return err
		}
		return turnqueue.ErrPendingSave
	}
	return nil
}

func (s *Service) newChat(id string) *conversationChat {
	c := &conversationChat{svc: s, id: id}
	hooks := conversationops.QueueHooks{
		CheckForwardedHandoff: func(h *conversationops.HandoffAdmission) error { return s.checkForwardedHandoff(id, h) },
		CheckAdmission: func(ctx context.Context, binding conversationops.AdmissionBinding, q *conversationTurn) error {
			return s.saveAdmission(ctx, id, binding, q)
		},
		BeforeCancel: func(q *conversationTurn) error {
			return s.beforeCancel(id, q)
		},
		Execute: c.execute,
		Publish: c.publish,
		BeforeTurn: func(q *conversationTurn, _ <-chan struct{}) {
			c.mu.Lock()
			c.turnID = q.ID
			c.phase, c.steerable = ConversationPhasePreparing, false
			c.reply = gateway.Reply{}
			c.events = acpchunk.EventLog{}
			c.execution = nil
			c.mu.Unlock()
		},
		// The turn context is the only cancellation signal. The ACP reader
		// sends it with its own operation ID and waits for confirmation.
		SteerTarget: func() (uint, bool) {
			c.mu.Lock()
			sid, running := c.sandboxID, c.phase == ConversationPhaseRunning
			c.mu.Unlock()
			return sid, running
		},
		Steer: func(ctx context.Context, sid uint, target string, item *conversationTurn, claim func() bool) turnqueue.SteerResult {
			if err := s.checkSender(ctx, id, item); err != nil {
				return turnqueue.SteerRejected
			}
			ctx = gateway.WithSteerIntent(ctx, target, item.ID)
			return s.steerSandboxTurn(ctx, id, sid, item.Text, item.Images, claim)
		},
	}
	c.sess, c.stream = conversationops.NewQueue(id, s.runtime.PendingStore(), hooks)
	c.observer = conversationops.NewQueueObserver(s.runtime.PendingStore(), id, c.sess, c.stream)
	c.observer.ReadVersion = s.SubscriptionVersion
	return c
}

func (s *Service) findQueue(id string) *turnqueue.Session[*conversationTurn] {
	if c := s.lookup(id); c != nil {
		return c.sess
	}
	return nil
}

// QueueTurn keeps the caller's correlation ID separate from the server-assigned
// user message ID used by the queue and saved history.
func (s *Service) QueueTurn(id, user string, input conversationopsapi.TurnInput) (conversationopsapi.TurnWaiting, error) {
	return s.QueueTurnContext(context.Background(), id, user, input)
}

// QueueTurnContext correlates the HTTP receipt with the durable turn. The
// request lifetime must not cancel an accepted operation or affect its digest.
func (s *Service) QueueTurnContext(ctx context.Context, id, user string, input conversationopsapi.TurnInput) (conversationopsapi.TurnWaiting, error) {
	ack, replay, err := s.admitTurn(id, user, input)
	recordAdmission(ctx, ack.UserMsgID, replay, err)
	return ack.TurnWaiting, err
}

type turnAdmission struct {
	conversationopsapi.TurnWaiting
	claim string
}

// Only the controller that created the receipt may offer this input to the
// agent. A replay can arrive on another controller while delivery is pending.
func (s *Service) admitTurn(id, user string, input conversationopsapi.TurnInput) (ack turnAdmission, replay bool, err error) {
	row, err := s.requireWritable(id, user)
	if err != nil {
		return ack, false, err
	}
	if input.ClientMessageID == "" {
		return ack, false, apperr.New(http.StatusBadRequest, conversationcodes.ClientMessageIDInvalid, "clientMessageId is required", nil)
	}
	// Bind shared receipts to the sender, using the original request before
	// preview normalization so retries match receipts from older controllers.
	var request any = input
	var sender string
	if messageapi.IsProjectChat(row.ID) {
		sender = user
		request = struct {
			Actor string
			Input conversationopsapi.TurnInput
		}{sender, input}
	}
	digest, err := conversationops.ContentDigest(request)
	if err != nil {
		return ack, false, err
	}
	original, release, err := s.runtime.BeginSubmission(id, input.ClientMessageID, digest)
	if err != nil {
		return ack, false, err
	}
	if original != "" {
		ack.UserMsgID = original
		return ack, true, nil
	}
	defer release()
	turn := &conversationTurn{
		ClientMessageID: input.ClientMessageID, InlineSteer: input.Steer, Embedded: input.Embedded,
		Sender: sender, Text: input.Text, Images: input.Images, RequestDigest: digest,
		Annotations: messageapi.NormalizePreviewPicks(input.Annotations, 8),
	}
	waiting, err := s.sendConversationTurn(row, turn, input.References, nil)
	if err != nil {
		return ack, false, err
	}
	ack.Waiting, ack.UserMsgID, ack.claim = waiting, turn.ID, turn.AdmissionClaim
	return ack, turn.ReceiptReplay, nil
}

// LockWorkspaceAdmission serializes both direct prompts and handoffs with
// the shared sandbox writer before committing a receipt.
func (s *Service) LockWorkspaceAdmission(ctx context.Context, sandboxID uint) error {
	if sandboxID == 0 || s.sbx == nil {
		return nil
	}
	err := s.residentRecords.LockWorkspaceAdmission(ctx, sandboxID)
	if errors.Is(err, sandboxapi.ErrWorkspaceBusy) {
		return conversationErr(http.StatusConflict, conversationcodes.WorkspaceRecovering, "workspace recovery in progress")
	}
	return err
}

func (s *Service) checkAdmission(ctx context.Context, id string, b conversationops.AdmissionBinding) error {
	if err := s.LockWorkspaceAdmission(ctx, b.SandboxID); err != nil {
		return err
	}
	ok, err := s.LockChatAdmission(ctx, id, b.ChatID, b.Version, b.SandboxID)
	if err == nil && !ok {
		return conversationErr(http.StatusConflict, apperr.RequestConflict, "session changed before admission")
	}
	if err != nil {
		return err
	}
	return s.PinAttachments(ctx, id, b.TurnID, b.Attachments)
}

// Local and forwarded submissions run this guard in the FIFO transaction.
// The owner resolves context and reference anchors only when the turn starts.
func (s *Service) saveAdmission(ctx context.Context, id string, b conversationops.AdmissionBinding, q *conversationTurn) error {
	if b.Handoff != nil {
		if err := s.commitHandoff(ctx, id, b, q); err != nil {
			return err
		}
	} else if err := s.checkAdmission(ctx, id, b); err != nil {
		return err
	}
	if err := s.checkSender(ctx, id, q); err != nil {
		return err
	}
	return s.SaveQueuedUser(ctx, id, userInput(q))
}

func userInput(q *conversationTurn) conversationturn.UserTurn {
	input := conversationturn.UserTurn{
		Sender: q.Sender, Admitted: q.ClientMessageID != "", ID: q.ID, Claim: q.Claim, Text: q.Text, Images: q.Images,
		Annotations: q.Annotations, References: q.References,
	}
	if q.Command.Name != "" {
		input.CommandPrompt = &q.Command.Prompt
	}
	return input
}

func (s *Service) sendConversationTurn(row *conversationapi.Session, turn *conversationTurn, inputs []chatref.ReferenceInput, handoff *conversationops.HandoffAdmission) (int, error) {
	// Reject only new submissions (including tool handoffs), after receipt
	// replay and before forwarding to a queue owner that may ignore Sender.
	if s.legacyProjectWriters && messageapi.IsProjectChat(row.ID) {
		return 0, collaborationUnavailable()
	}
	// ReloadSession mutates row. Preserve the worker the sender addressed.
	id := row.ID
	b := conversationops.AdmissionBinding{Handoff: handoff, ChatID: row.ChatID, Version: row.ChatVersion, SandboxID: row.SandboxID}
	turn.Admission = &b
	turn.CheckAdmission = func(ctx context.Context) error { return s.saveAdmission(ctx, id, b, turn) }
	submitter := conversationops.Submitter{
		PrepareCommand: s.prepareConversationCommand,
		PrepareReferences: func(ctx context.Context, inputs []chatref.ReferenceInput) ([]chatref.Reference, error) {
			return s.References.Prepare(ctx, row, inputs)
		},
		Enqueue: s.runtime.Enqueue,
	}
	if s.sbx != nil {
		// Limit the resident lock to reading the selection. Network lookups,
		// attachments and remote delivery run after release. checkAdmission
		// fences both the original binding and the workspace at commit.
		submitter.Reload = func() (conversationops.SubmitTarget, error) {
			unlock, err := s.sbx.LockRecovery(context.Background(), b.SandboxID)
			if err != nil {
				return conversationops.SubmitTarget{}, err
			}
			defer unlock()
			if err := s.ReloadSession(row); err != nil {
				return conversationops.SubmitTarget{}, err
			}
			return conversationSubmitTarget(row), nil
		}
	}
	return submitter.Send(conversationSubmitTarget(row), turn, inputs)
}

func conversationSubmitTarget(row *conversationapi.Session) conversationops.SubmitTarget {
	return conversationops.SubmitTarget{ID: row.ID, SandboxID: row.SandboxID, Status: row.Status, AgentName: row.AgentName}
}

func (s *Service) queueActions() conversationops.QueueActions {
	var binding conversationops.AdmissionBinding
	return conversationops.QueueActions{
		RequireOwner: func(id, user string) error {
			row, err := s.requireWritable(id, user)
			if err == nil {
				binding = conversationops.AdmissionBinding{ChatID: row.ChatID, Version: row.ChatVersion, SandboxID: row.SandboxID}
			}
			return err
		},
		EditWaiting: func(ctx context.Context, id string, action turnqueue.EditAction, ids []string) (bool, error) {
			return s.runtime.EditWaiting(ctx, id, action, ids, func(tx context.Context) error { return s.checkAdmission(tx, id, binding) })
		},
		Lookup:  s.findQueue,
		Pending: s.runtime.PendingStore(),
	}
}

// SteerQueued handles a pending turn now: the running turn takes it when the
// agent supports that, otherwise the running turn is interrupted and this one
// runs next.
func (s *Service) SteerQueued(ctx context.Context, id, user, turnID string) (turnqueue.SteerOutcome, error) {
	return s.queueActions().Steer(ctx, id, user, turnID, nil)
}

// RemoveQueued drops one pending turn.
func (s *Service) RemoveQueued(id, user, turnID string) error {
	return s.queueActions().Remove(id, user, turnID)
}

// ReorderQueued reorders pending turns.
func (s *Service) ReorderQueued(id, user string, ids []string) error {
	return s.queueActions().Reorder(id, user, ids)
}

// Subscribe streams a session: queue_state snapshot, the active turn, then
// live frames. The returned func unsubscribes.
func (s *Service) Subscribe(id, user string, afterSeq int, streamID string) (<-chan turnqueue.Event, func(), error) {
	row, err := s.Require(id, user)
	if err != nil {
		return nil, nil, err
	}
	c := s.runtime.Acquire(id)
	// The session version is shared across nodes. Restarting the session
	// invalidates earlier cursors even when the database survives.
	generation := fmt.Sprintf("%s-%d", row.ID, row.ChatVersion)
	if streamID != generation {
		afterSeq = -1
	}
	return c.observer.Subscribe(afterSeq, row, func(qs map[string]any, busy bool) {
		c.mu.Lock()
		if busy && c.phase != ConversationPhaseIdle {
			qs["phase"], qs["steerable"] = string(c.phase), c.steerable
			qs["userMsgId"] = c.turnID
			if c.execution != nil {
				qs["execution"] = c.execution
			}
		}
		c.mu.Unlock()
	}, func(qs map[string]any) {
		applyConversationResumeSnapshot(qs, row)
		qs["streamId"] = generation
	})
}

// MessageReceipt checks admission without waking the session or its sandbox.
func (s *Service) MessageReceipt(ctx context.Context, id, user, requestID string) (conversationopsapi.Receipt, error) {
	if _, err := s.Require(id, user); err != nil {
		return conversationopsapi.Receipt{}, err
	}
	turn, known, err := s.runtime.LookupReceipt(ctx, id, requestID, "")
	receipt := conversationopsapi.Receipt{State: conversationopsapi.ReceiptUnknown}
	if err == nil && known {
		receipt.State = conversationopsapi.ReceiptAbsent
		if turn != "" {
			receipt.State = conversationopsapi.ReceiptAccepted
			receipt.UserMsgID = turn
		}
	}
	return receipt, err
}

func (s projectBackend) CanResume() bool { return s.env != nil }
