package session

import (
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"sync/atomic"

	"github.com/cocofhu/grasp/internal/acpchunk"
	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/blob"
	"github.com/cocofhu/grasp/internal/chatsession"
	conversationapi "github.com/cocofhu/grasp/internal/conversation/api"
	"github.com/cocofhu/grasp/internal/conversationops"
	conversationopsapi "github.com/cocofhu/grasp/internal/conversationops/api"
	"github.com/cocofhu/grasp/internal/models"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

func (s *ConversationService) newConversationRuntime() *conversationops.Runtime[conversationChat] {
	ports := conversationops.RuntimePorts[conversationChat]{
		NewChat:   s.newChat,
		QueueOf:   func(c *conversationChat) *chatsession.Session[*conversationTurn] { return c.sess },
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
		SessionIDs:  s.SessionsUsingSandbox,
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
	pending := chatsession.NewPendingStore(s.db).WithDiscard(s.StopDiscardedInputs)
	return conversationops.NewRuntime(&s.mu, pending, ports)
}

func (s *ConversationService) lookup(id string) *conversationChat {
	return s.runtime.Lookup(id)
}

// RestoreQueuedTurns restores previously unfinished turns once the sandbox hooks are wired.
func (s *ConversationService) RestoreQueuedTurns() {
	s.runtime.RestoreQueuedTurns()
}

func (s *ConversationService) retryDeferredRestores(sandboxID uint) {
	s.runtime.RetryDeferredRestores(sandboxID)
}

func (s *ConversationService) clearDeferredQueue(id string) {
	_ = s.runtime.ClearDeferred(id) // Closed sessions retry cleanup at recovery.
}

func (s *ConversationService) newChat(id string) *conversationChat {
	c := &conversationChat{svc: s, id: id, streamID: rand.Text()}
	var observing atomic.Bool
	hooks := conversationops.QueueHooks{
		BeforeCancel: func(q *conversationTurn) error {
			if !q.ResumeStartedAt.IsZero() {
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
				if errors.Is(err, chatsession.ErrQueueReplaced) {
					return err
				}
				return chatsession.ErrPendingSave
			}
			return nil
		},
		Execute: c.execute,
		Publish: c.publish,
		BeforeTurn: func(q *conversationTurn, _ <-chan struct{}) {
			c.mu.Lock()
			observing.Store(!q.ResumeStartedAt.IsZero())
			c.turnID = q.ID
			c.phase = ConversationPhasePreparing
			c.reply = sandbox.Reply{}
			c.events = acpchunk.EventLog{}
			c.execution = nil
			c.mu.Unlock()
		},
		CancelTurn: func() {
			// The resumed ACP reader handles cancellation through its context,
			// with the exact operation ID and the normal acknowledgement wait.
			if observing.Load() {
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
		Backend: func() any {
			if s.env != nil && s.chat == nil {
				if client := s.env.SessionClient(id); client != nil {
					return sessionSteerer{client}
				}
				return nil
			}
			return s.chat
		},
	}
	c.sess, c.stream = conversationops.NewQueue(id, s.SessionLanguage(id), s.runtime.PendingStore(), hooks)
	return c
}

func (s *ConversationService) findQueue(id string) *chatsession.Session[*conversationTurn] {
	if c := s.lookup(id); c != nil {
		return c.sess
	}
	return nil
}

// ConversationTurnInput carries a Conversation message and the optional ID used to match queue events.
type ConversationTurnInput struct {
	ClientMessageID string                   `json:"clientMessageId"`
	Text            string                   `json:"text"`
	Images          []models.PromptImage     `json:"images,omitempty"`
	Annotations     []models.ReactAnnotation `json:"annotations,omitempty"`
	References      []ReferenceInput         `json:"references,omitempty"`
	// Steer handles the turn now instead of in queue order.
	Steer bool `json:"steer"`
}

// QueueTurn keeps the caller's correlation ID separate from the server-assigned
// user message ID used by the queue and saved history.
func (s *ConversationService) QueueTurn(id, user string, input ConversationTurnInput) (conversationopsapi.TurnWaiting, error) {
	row, err := s.requireWritable(id, user)
	if err != nil {
		return conversationopsapi.TurnWaiting{}, err
	}
	turn := &conversationTurn{ClientMessageID: input.ClientMessageID, Text: input.Text, Images: input.Images, Annotations: input.Annotations}
	if input.ClientMessageID != "" {
		turn.RequestDigest, err = conversationops.ContentDigest(input)
		if err != nil {
			return conversationopsapi.TurnWaiting{}, err
		}
		original, release, err := s.runtime.BeginSubmission(id, input.ClientMessageID, turn.RequestDigest)
		if err != nil {
			return conversationopsapi.TurnWaiting{}, err
		}
		if original != "" {
			return conversationopsapi.TurnWaiting{UserMsgID: original}, nil
		}
		defer release()
	}
	waiting, err := s.sendConversationTurn(row, turn, input.References)
	if err != nil {
		return conversationopsapi.TurnWaiting{}, err
	}
	return conversationopsapi.TurnWaiting{Waiting: waiting, UserMsgID: turn.ID}, nil
}

// SendPreview queues a share turn with references already validated without the owner's credentials.
func (s *ConversationService) SendPreview(id, user, text string, images []models.PromptImage, refs []models.MessageReference, picks []models.ReactAnnotation) error {
	row, err := s.requireWritable(id, user)
	if err != nil {
		return err
	}
	_, err = s.sendConversationTurn(row, &conversationTurn{Text: text, Images: images, References: refs, Annotations: picks, PreviewShared: true}, nil)
	return err
}

func (s *ConversationService) sendConversationTurn(row *conversationapi.Session, turn *conversationTurn, inputs []ReferenceInput) (int, error) {
	submitter := conversationops.Submitter{
		Reload: func() (conversationops.SubmitTarget, error) {
			if err := s.ReloadSession(row); err != nil {
				return conversationops.SubmitTarget{}, err
			}
			return conversationSubmitTarget(row), nil
		},
		PrepareCommand: s.prepareConversationCommand,
		PrepareReferences: func(ctx context.Context, inputs []ReferenceInput) ([]models.MessageReference, error) {
			return s.prepareReferences(ctx, row, inputs)
		},
		Enqueue: s.runtime.Enqueue,
	}
	if s.sbx != nil {
		submitter.LockResident = s.sbx.LockRecovery
	}
	return submitter.Send(conversationSubmitTarget(row), turn, inputs)
}

func conversationSubmitTarget(row *conversationapi.Session) conversationops.SubmitTarget {
	return conversationops.SubmitTarget{ID: row.ID, SandboxID: row.SandboxID, Status: row.Status, AgentName: row.AgentName}
}

func (s *ConversationService) queueActions() conversationops.QueueActions {
	return conversationops.QueueActions{
		RequireOwner: func(id, user string) error {
			_, err := s.requireWritable(id, user)
			return err
		},
		Lookup:        s.findQueue,
		ClearDeferred: s.runtime.CancelDeferred,
	}
}

// Cancel stops the active turn and drops queued ones.
func (s *ConversationService) Cancel(id, user string) error {
	return s.queueActions().Cancel(id, user)
}

// CancelPreviewTurn preserves Conversation's clear-queue policy, but refuses stale
// public requests before either the queue or the runtime can be affected.
func (s *ConversationService) CancelPreviewTurn(id, user, turnID string) error {
	return s.queueActions().CancelPreview(id, user, turnID)
}

// SteerQueued handles a pending turn now: the running turn takes it when the
// agent supports that, otherwise the running turn is interrupted and this one
// runs next.
func (s *ConversationService) SteerQueued(ctx context.Context, id, user, turnID string) (chatsession.SteerOutcome, error) {
	return s.queueActions().Steer(ctx, id, user, turnID)
}

// RemoveQueued drops one pending turn.
func (s *ConversationService) RemoveQueued(id, user, turnID string) error {
	return s.queueActions().Remove(id, user, turnID)
}

// ReorderQueued reorders pending turns.
func (s *ConversationService) ReorderQueued(id, user string, ids []string) error {
	return s.queueActions().Reorder(id, user, ids)
}

// Subscribe streams a session: queue_state snapshot, the active turn, then
// live frames. The returned func unsubscribes.
func (s *ConversationService) Subscribe(id, user string, afterSeq int, streamID string) (<-chan chatsession.Event, func(), error) {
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
	ch, unsub := conversationops.Subscribe(c.sess, c.stream, afterSeq, func(qs map[string]any, busy bool) {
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
	return ch, unsub, nil
}

// MessageReceipt checks admission without waking the session or its sandbox.
func (s *ConversationService) MessageReceipt(ctx context.Context, id, user, requestID string) (conversationopsapi.Receipt, error) {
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

type sessionSteerer struct{ client *sandbox.ACPClient }

func (s sessionSteerer) Steer(ctx context.Context, _ uint, text string, images []models.PromptImage) (sandbox.SteerStatus, error) {
	return s.client.Steer(ctx, text, images)
}
func (s *ConversationService) steerable(id string) bool {
	if s.env == nil {
		return false
	}
	c := s.env.SessionClient(id)
	return c != nil && c.IsConnected() && c.SupportsSteer()
}
