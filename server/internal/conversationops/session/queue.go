package session

import (
	"context"
	"crypto/rand"
	"errors"
	"net/http"

	"github.com/google/uuid"

	"github.com/cocofhu/grasp/internal/acpchunk"
	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/blob"
	conversationapi "github.com/cocofhu/grasp/internal/conversation/api"
	"github.com/cocofhu/grasp/internal/conversationops"
	conversationopsapi "github.com/cocofhu/grasp/internal/conversationops/api"
	"github.com/cocofhu/grasp/internal/gateway"
	"github.com/cocofhu/grasp/internal/models"
	refapi "github.com/cocofhu/grasp/internal/reference/api"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	"github.com/cocofhu/grasp/internal/turnqueue"
)

func (s *Service) newConversationRuntime() *conversationops.Runtime[conversationChat] {
	ports := conversationops.RuntimePorts[conversationChat]{
		NewChat:   s.newChat,
		QueueOf:   func(c *conversationChat) *turnqueue.Session[*conversationTurn] { return c.sess },
		ChatReady: func() bool { return s.chat != nil || s.env != nil },
		IngestImages: func(ctx context.Context, images []models.PromptImage) ([]models.PromptImage, error) {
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
		Settle:      s.SettleOwnedTurn,
		ResumeStart: s.UnfinishedTurnStart,
		CanResume:   func() bool { return s.env != nil && s.chat == nil },
	}
	if s.sbx != nil {
		ports.SandboxState = func(id uint) (models.SandboxStatus, error) {
			row, err := s.sbx.Get(id)
			if err != nil {
				var status models.SandboxStatus
				return status, err
			}
			return row.Status, nil
		}
	}
	pending := turnqueue.NewPendingStore(s.db).WithDiscard(s.StopDiscardedInputs)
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
		client := s.env.SessionClient(id)
		if client == nil || !client.IsConnected() || client.InFlightOpID() != "g-"+q.ID {
			return apperr.New(http.StatusServiceUnavailable, apperr.SessionRecovering, "waiting to reconnect to the active turn", nil)
		}
		return nil
	}
	if q.HandoffContextID == nil {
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
	c := &conversationChat{svc: s, id: id, streamID: rand.Text()}
	hooks := conversationops.QueueHooks{
		CheckAdmission: func(ctx context.Context, binding conversationops.AdmissionBinding) error {
			return s.checkAdmission(ctx, id, binding)
		},
		BeforeCancel: func(q *conversationTurn) error {
			return s.beforeCancel(id, q)
		},
		Execute: c.execute,
		Publish: c.publish,
		BeforeTurn: func(q *conversationTurn, _ <-chan struct{}) {
			c.mu.Lock()
			c.turnID = q.ID
			c.phase = ConversationPhasePreparing
			c.reply = gateway.Reply{}
			c.events = acpchunk.EventLog{}
			c.execution = nil
			c.mu.Unlock()
		},
		CancelTurn: func() {
			// The resumed ACP reader handles cancellation through its context,
			// with the exact operation ID and the normal acknowledgement wait.
			if active, ok := c.sess.Active(); ok && !active.ResumeStartedAt.IsZero() {
				return
			}
			if s.env != nil && s.chat == nil {
				if client := s.env.SessionClient(id); client != nil {
					_ = client.Cancel()
				}
				return
			}

			c.mu.Lock()
			sid := c.sandboxID
			c.mu.Unlock()
			if s.chat != nil && sid != 0 {
				s.chat.Cancel(sid)
			}
		},
		SteerTarget: func() (uint, bool) {
			c.mu.Lock()
			sid, running := c.sandboxID, c.phase == ConversationPhaseRunning
			c.mu.Unlock()
			return sid, running
		},
		Steer: func(ctx context.Context, sid uint, target string, item *conversationTurn, claim func() bool) turnqueue.SteerResult {
			ctx = gateway.WithSteerIntent(ctx, target, item.ID)
			return s.steerSandboxTurn(ctx, id, sid, item.Text, item.Images, claim)
		},
	}
	c.sess, c.stream = conversationops.NewQueue(id, s.SessionLanguage(id), s.runtime.PendingStore(), hooks)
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
	turn, waiting, err := s.admitTurn(id, user, input)
	if err != nil {
		return conversationopsapi.TurnWaiting{}, err
	}
	return conversationopsapi.TurnWaiting{Waiting: waiting, UserMsgID: turn.ID}, nil
}

// Only the controller that created the receipt may offer this input to the
// agent. A replay can arrive on another controller while delivery is pending.
func (s *Service) admitTurn(id, user string, input conversationopsapi.TurnInput) (*conversationTurn, int, error) {
	row, err := s.requireWritable(id, user)
	if err != nil {
		return nil, 0, err
	}
	turn := &conversationTurn{
		ClientMessageID: input.ClientMessageID, InlineSteer: input.Steer,
		Text: input.Text, Images: input.Images, Annotations: input.Annotations,
	}
	if input.Steer && input.ClientMessageID == "" {
		// The owner may finish this input before we can offer it as a steer.
		// Keep this receipt outside the namespace of client-supplied UUIDs.
		turn.InternalReceiptID = "steer:" + uuid.NewString()
	}
	if key, _ := turn.ReceiptKey(); key != "" {
		turn.RequestDigest, err = conversationops.ContentDigest(input)
		if err != nil {
			return nil, 0, err
		}
		original, release, err := s.runtime.BeginSubmission(id, key, turn.RequestDigest)
		if err != nil {
			return nil, 0, err
		}
		if original != "" {
			turn.ID, turn.ReceiptReplay = original, true
			return turn, 0, nil
		}
		defer release()
	}
	waiting, err := s.sendConversationTurn(row, turn, input.References)
	return turn, waiting, err
}

// SendPreview queues a share turn with references already validated without the owner's credentials.
func (s *Service) SendPreview(id, user, text string, images []models.PromptImage, refs []models.MessageReference, picks []models.ReactAnnotation) error {
	row, err := s.requireWritable(id, user)
	if err != nil {
		return err
	}
	_, err = s.sendConversationTurn(row, &conversationTurn{Text: text, Images: images, References: refs, Annotations: picks, PreviewShared: true}, nil)
	return err
}

// LockWorkspaceAdmission serializes both direct prompts and handoffs with
// the shared sandbox writer before committing a receipt.
func (s *Service) LockWorkspaceAdmission(ctx context.Context, sandboxID uint) error {
	if sandboxID == 0 || s.sbx == nil {
		return nil
	}
	err := s.residentRecords.LockWorkspaceAdmission(ctx, sandboxID)
	if errors.Is(err, sandboxapi.ErrWorkspaceBusy) {
		return conversationErr(http.StatusConflict, apperr.SessionBusy, "workspace recovery in progress")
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
	return err
}

func (s *Service) sendConversationTurn(row *conversationapi.Session, turn *conversationTurn, inputs []refapi.ReferenceInput) (int, error) {
	// ReloadSession mutates row. Preserve the worker the sender addressed.
	id := row.ID
	b := conversationops.AdmissionBinding{ChatID: row.ChatID, Version: row.ChatVersion, SandboxID: row.SandboxID}
	turn.Admission = &b
	turn.CheckAdmission = func(ctx context.Context) error { return s.checkAdmission(ctx, id, b) }
	submitter := conversationops.Submitter{
		PrepareCommand: s.prepareConversationCommand,
		PrepareReferences: func(ctx context.Context, inputs []refapi.ReferenceInput) ([]models.MessageReference, error) {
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
	return conversationops.QueueActions{
		RequireOwner: func(id, user string) error {
			_, err := s.requireWritable(id, user)
			return err
		},
		Lookup:      s.findQueue,
		Pending:     s.runtime.PendingStore(),
		CancelTurns: s.runtime.CancelTurns,
	}
}

// Cancel stops the active turn and drops queued ones.
func (s *Service) Cancel(id, user string) error {
	return s.queueActions().Cancel(id, user)
}

// CancelPreviewTurn preserves Conversation's clear-queue policy, but refuses stale
// public requests before either the queue or the runtime can be affected.
func (s *Service) CancelPreviewTurn(id, user, turnID string) error {
	return s.queueActions().CancelPreview(id, user, turnID)
}

// SteerQueued handles a pending turn now: the running turn takes it when the
// agent supports that, otherwise the running turn is interrupted and this one
// runs next.
func (s *Service) SteerQueued(ctx context.Context, id, user, turnID string) (turnqueue.SteerOutcome, error) {
	return s.queueActions().Steer(ctx, id, user, turnID)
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
	// The sequence and session generation both restart with the process.
	// Match the cursor against the acquired stream before filtering its replay.
	if streamID != c.streamID {
		afterSeq = -1
	}
	return c.observer.Subscribe(afterSeq, row, func(qs map[string]any, busy bool) {
		c.mu.Lock()
		if busy && c.phase != ConversationPhaseIdle {
			qs["phase"] = string(c.phase)
			qs["userMsgId"] = c.turnID
			if c.execution != nil {
				qs["execution"] = c.execution
			}
		}
		c.mu.Unlock()
	}, func(qs map[string]any) {
		applyConversationResumeSnapshot(qs, row)
		if s.sbx != nil && row.SandboxID != 0 {
			qs["steerable"] = s.steerable(row.ID)
		}
		qs["streamId"] = c.streamID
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

type sessionSteerer struct{ client *gateway.ACPClient }

func (s sessionSteerer) Steer(ctx context.Context, _ uint, text string, images []models.PromptImage) (gateway.SteerStatus, error) {
	return s.client.Steer(ctx, text, images)
}
func (s *Service) steerable(id string) bool {
	if s.env == nil {
		return false
	}
	c := s.env.SessionClient(id)
	return c != nil && c.IsConnected() && c.SupportsSteer()
}
