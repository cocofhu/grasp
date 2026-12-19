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
	"github.com/cocofhu/grasp/internal/models"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/soloflow"
	soloflowapi "github.com/cocofhu/grasp/internal/soloflow/api"
)

func (s *SoloService) newSoloRuntime() *soloflow.Runtime[soloChat] {
	ports := soloflow.RuntimePorts[soloChat]{
		NewChat:   s.newChat,
		QueueOf:   func(c *soloChat) *chatsession.Session[*soloTurn] { return c.sess },
		ChatReady: func() bool { return s.chat != nil || s.env != nil },
		IngestImages: func(ctx context.Context, images []models.PromptImage) ([]models.PromptImage, error) {
			return blob.IngestPromptImages(ctx, s.blobs, images)
		},
		LoadSession: func(id string) (soloflow.RestoreTarget, error) {
			row, err := s.Load(id)
			if err != nil {
				return soloflow.RestoreTarget{}, err
			}
			return soloflow.RestoreTarget{Status: row.Status, SandboxID: row.SandboxID}, nil
		},
		SessionIDs:  s.SessionsUsingSandbox,
		Settle:      s.SettleInterruptedTurn,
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
	return soloflow.NewRuntime(&s.mu, pending, ports)
}

const soloPendingSurface = soloflow.PendingSurface

func (s *SoloService) lookup(id string) *soloChat {
	return s.runtime.Lookup(id)
}

// RestoreQueuedTurns restores previously unfinished turns once the sandbox hooks are wired.
func (s *SoloService) RestoreQueuedTurns() {
	s.runtime.RestoreQueuedTurns()
}

func (s *SoloService) retryDeferredRestores(sandboxID uint) {
	s.runtime.RetryDeferredRestores(sandboxID)
}

func (s *SoloService) clearDeferredQueue(id string) {
	_ = s.runtime.ClearDeferred(id) // Closed sessions retry cleanup at recovery.
}

func (s *SoloService) newChat(id string) *soloChat {
	c := &soloChat{svc: s, id: id, streamID: rand.Text()}
	var observing atomic.Bool
	hooks := soloflow.QueueHooks{
		BeforeCancel: func(q *soloTurn) error {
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
		BeforeTurn: func(q *soloTurn, _ <-chan struct{}) {
			c.mu.Lock()
			observing.Store(!q.ResumeStartedAt.IsZero())
			c.turnID = q.ID
			c.phase = SoloPhasePreparing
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
			sid, running := c.sandboxID, c.phase == SoloPhaseRunning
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
	c.sess, c.stream = soloflow.NewQueue(id, s.SessionLanguage(id), s.runtime.PendingStore(), hooks)
	return c
}

func (s *SoloService) findQueue(id string) *chatsession.Session[*soloTurn] {
	if c := s.lookup(id); c != nil {
		return c.sess
	}
	return nil
}

// SoloTurnInput carries a Solo message and the optional ID used to match queue events.
type SoloTurnInput struct {
	ClientMessageID string                   `json:"clientMessageId"`
	Text            string                   `json:"text"`
	Images          []models.PromptImage     `json:"images,omitempty"`
	Annotations     []models.ReactAnnotation `json:"annotations,omitempty"`
	References      []ReferenceInput         `json:"references,omitempty"`
	// Steer handles the turn now instead of in queue order.
	Steer bool `json:"steer"`
}

// SendWithReferences queues a user turn with explicit @ picks and returns the
// number of turns ahead of it. References only come from refs; the text is
// never parsed for @.
func (s *SoloService) SendWithReferences(id, user, text string, images []models.PromptImage, refs []ReferenceInput, picks ...models.ReactAnnotation) (int, error) {
	result, err := s.QueueTurn(id, user, SoloTurnInput{Text: text, Images: images, References: refs, Annotations: picks})
	return result.Waiting, err
}

// QueueTurn keeps the caller's correlation ID separate from the server-assigned
// user message ID used by the queue and saved history.
func (s *SoloService) QueueTurn(id, user string, input SoloTurnInput) (soloflowapi.TurnWaiting, error) {
	row, err := s.requireWritable(id, user)
	if err != nil {
		return soloflowapi.TurnWaiting{}, err
	}
	turn := &soloTurn{ClientMessageID: input.ClientMessageID, Text: input.Text, Images: input.Images, Annotations: input.Annotations}
	if input.ClientMessageID != "" {
		turn.RequestDigest, err = soloflow.ContentDigest(input)
		if err != nil {
			return soloflowapi.TurnWaiting{}, err
		}
		original, release, err := s.runtime.BeginSubmission(id, input.ClientMessageID, turn.RequestDigest)
		if err != nil {
			return soloflowapi.TurnWaiting{}, err
		}
		if original != "" {
			return soloflowapi.TurnWaiting{UserMsgID: original, Admission: soloflowapi.AdmissionQueue}, nil
		}
		defer release()
	}
	waiting, err := s.sendSoloTurn(row, turn, input.References)
	if err != nil {
		return soloflowapi.TurnWaiting{}, err
	}
	result := soloflowapi.TurnWaiting{Waiting: waiting}
	if input.ClientMessageID != "" {
		result.UserMsgID = turn.ID
		result.Admission = soloflowapi.AdmissionQueue
	}
	return result, nil
}

// SendPreview queues a share turn with references already validated without the owner's credentials.
func (s *SoloService) SendPreview(id, user, text string, images []models.PromptImage, refs []models.MessageReference, picks []models.ReactAnnotation) error {
	row, err := s.requireWritable(id, user)
	if err != nil {
		return err
	}
	_, err = s.sendSoloTurn(row, &soloTurn{Text: text, Images: images, References: refs, Annotations: picks, PreviewShared: true}, nil)
	return err
}

func (s *SoloService) sendSoloTurn(row *models.SoloSession, turn *soloTurn, inputs []ReferenceInput) (int, error) {
	submitter := soloflow.Submitter{
		Reload: func() (soloflow.SubmitTarget, error) {
			if err := s.ReloadSession(row); err != nil {
				return soloflow.SubmitTarget{}, err
			}
			return soloSubmitTarget(row), nil
		},
		PrepareCommand: s.prepareSoloCommand,
		PrepareReferences: func(ctx context.Context, inputs []ReferenceInput) ([]models.MessageReference, error) {
			return s.prepareReferences(ctx, row, inputs)
		},
		Enqueue: s.runtime.Enqueue,
	}
	if s.sbx != nil {
		submitter.LockResident = s.sbx.LockRecovery
	}
	return submitter.Send(soloSubmitTarget(row), turn, inputs)
}

func soloSubmitTarget(row *models.SoloSession) soloflow.SubmitTarget {
	return soloflow.SubmitTarget{ID: row.ID, SandboxID: row.SandboxID, Status: row.Status, AgentName: row.AgentName}
}

func (s *SoloService) queueActions() soloflow.QueueActions {
	return soloflow.QueueActions{
		RequireOwner: func(id, user string) error {
			_, err := s.requireWritable(id, user)
			return err
		},
		Lookup:        s.findQueue,
		ClearDeferred: s.runtime.CancelDeferred,
	}
}

// Cancel stops the active turn and drops queued ones.
func (s *SoloService) Cancel(id, user string) error {
	return s.queueActions().Cancel(id, user)
}

// CancelPreviewTurn preserves Solo's clear-queue policy, but refuses stale
// public requests before either the queue or the runtime can be affected.
func (s *SoloService) CancelPreviewTurn(id, user, turnID string) error {
	return s.queueActions().CancelPreview(id, user, turnID)
}

// SendAndSteer queues a user turn and handles it at once (SteerQueued).
func (s *SoloService) SendAndSteer(ctx context.Context, id, user, text string, images []models.PromptImage, refs []ReferenceInput, picks ...models.ReactAnnotation) (chatsession.SteerOutcome, error) {
	row, err := s.requireWritable(id, user)
	if err != nil {
		return chatsession.SteerOutcomeUnset, err
	}
	turn := &soloTurn{Text: text, Images: images, Annotations: picks}
	if _, err := s.sendSoloTurn(row, turn, refs); err != nil {
		return chatsession.SteerOutcomeUnset, err
	}
	return soloflow.SteerPending(ctx, s.findQueue(id), turn.ID)
}

// SteerQueued handles a pending turn now: the running turn takes it when the
// agent supports that, otherwise the running turn is interrupted and this one
// runs next.
func (s *SoloService) SteerQueued(ctx context.Context, id, user, turnID string) (chatsession.SteerOutcome, error) {
	return s.queueActions().Steer(ctx, id, user, turnID)
}

// RemoveQueued drops one pending turn.
func (s *SoloService) RemoveQueued(id, user, turnID string) error {
	return s.queueActions().Remove(id, user, turnID)
}

// ReorderQueued reorders pending turns.
func (s *SoloService) ReorderQueued(id, user string, ids []string) error {
	return s.queueActions().Reorder(id, user, ids)
}

// Subscribe streams a session: queue_state snapshot, the active turn, then
// live frames. The returned func unsubscribes.
func (s *SoloService) Subscribe(id, user string, afterSeq int, streamID ...string) (<-chan chatsession.Event, func(), error) {
	row, err := s.Require(id, user)
	if err != nil {
		return nil, nil, err
	}
	c := s.runtime.Acquire(id)
	// The sequence and session generation both restart with the process.
	// Match the cursor against the acquired stream before filtering its replay.
	if len(streamID) > 0 && streamID[0] != "" && streamID[0] != c.streamID {
		afterSeq = -1
	}
	ch, unsub := soloflow.Subscribe(c.sess, c.stream, afterSeq, func(qs map[string]any, busy bool) {
		c.mu.Lock()
		if busy && c.phase != SoloPhaseIdle {
			qs["phase"] = string(c.phase)
			qs["userMsgId"] = c.turnID
			if c.execution != nil {
				qs["execution"] = c.execution
			}
		}
		c.mu.Unlock()
	}, func(qs map[string]any) {
		applySoloResumeSnapshot(qs, row)
		if s.sbx != nil && row.SandboxID != 0 {
			qs["steerable"] = s.steerable(row.ID)
		}
		// A client that supplied a correlation ID can distinguish its
		// turns from untagged inputs from shared previews or older clients.
		qs["echoesClientMessageId"] = true
		qs["streamId"] = c.streamID
	})
	return ch, unsub, nil
}

// MessageReceipt checks admission without waking the session or its sandbox.
func (s *SoloService) MessageReceipt(ctx context.Context, id, user, requestID string) (soloflowapi.Receipt, error) {
	if _, err := s.Require(id, user); err != nil {
		return soloflowapi.Receipt{}, err
	}
	turn, known, err := s.runtime.LookupReceipt(ctx, id, requestID, "")
	receipt := soloflowapi.Receipt{State: soloflowapi.ReceiptUnknown}
	if err == nil && known {
		receipt.State = soloflowapi.ReceiptAbsent
		if turn != "" {
			receipt.State = soloflowapi.ReceiptAccepted
			receipt.UserMsgID = turn
		}
	}
	return receipt, err
}

type sessionSteerer struct{ client *sandbox.ACPClient }

func (s sessionSteerer) Steer(ctx context.Context, _ uint, text string, images []models.PromptImage) (sandbox.SteerStatus, error) {
	return s.client.Steer(ctx, text, images)
}
func (s *SoloService) steerable(id string) bool {
	if s.env == nil {
		return false
	}
	c := s.env.SessionClient(id)
	return c != nil && c.IsConnected() && c.SupportsSteer()
}
