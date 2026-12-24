// Package conversationtest provides a memory implementation and shared Conversation record contracts.
package conversationtest

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	conversationcodes "github.com/cocofhu/grasp/plugins/conversation/api/errcodes"
	"github.com/cocofhu/grasp/plugins/conversation/records/api"
	sessionavatar "github.com/cocofhu/grasp/plugins/conversation/records/api/avatar"
)

const (
	statusStarting = "starting"
	statusRunning  = "running"
	statusClosing  = "closing"
	statusClosed   = "closed"
	roleUser       = "user"
	roleAssistant  = "assistant"
)

// Records exercises the existing Conversation record operations through public DTOs.
type Records interface {
	CreateSession(*api.SessionRecord) error
	UpdatePresentation(ctx context.Context, id, user string, patch api.SessionPatch) error
	Require(id, user string) (*api.SessionRecord, error)
	ListOwned(user string, activeOnly bool) ([]api.SessionRecord, error)
	Messages(id, user string) ([]api.Message, error)
	ReadMessagePage(id, user, before string, limit int) ([]api.Message, bool, error)
}

// Seed provides the sessions and already projected messages visible to callers.
type Seed struct {
	Sessions []api.SessionRecord
	Messages []api.Message
}

// Fake stores Conversation records and provides the existing owner-scoped read operations.
type Fake struct {
	mu       sync.RWMutex
	sessions map[string]api.SessionRecord
	messages map[string][]api.Message
}

var _ Records = (*Fake)(nil)

// NewFake starts an isolated record store from the given fixtures.
func NewFake(seed Seed) *Fake {
	fake := &Fake{
		sessions: make(map[string]api.SessionRecord, len(seed.Sessions)),
		messages: make(map[string][]api.Message),
	}
	for _, session := range seed.Sessions {
		fake.sessions[session.ID] = cloneSession(session)
	}
	for _, message := range seed.Messages {
		history := fake.messages[message.SessionID]
		fake.messages[message.SessionID] = append(history, cloneMessage(message))
	}
	return fake
}

func (f *Fake) CreateSession(row *api.SessionRecord) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, exists := f.sessions[row.ID]; exists {
		return errors.New("conversation ID already exists")
	}
	now := time.Now()
	if row.CreatedAt.IsZero() {
		row.CreatedAt = now
	}
	if row.UpdatedAt.IsZero() {
		row.UpdatedAt = now
	}
	row.Avatar = sessionavatar.Random()
	f.sessions[row.ID] = cloneSession(*row)
	return nil
}

func (f *Fake) UpdatePresentation(ctx context.Context, id, user string, patch api.SessionPatch) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if row, exists := f.sessions[id]; exists && row.UserID == user && !row.WorkspaceDeleted {
		if patch.Title != nil {
			row.Title = *patch.Title
		}
		if patch.Avatar != nil {
			row.Avatar = *patch.Avatar
		}
		row.UpdatedAt = time.Now()
		f.sessions[id] = row
	}
	return nil
}

func (f *Fake) Require(id, user string) (*api.SessionRecord, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.require(id, user)
}

func (f *Fake) require(id, user string) (*api.SessionRecord, error) {
	row, ok := f.sessions[strings.TrimSpace(id)]
	if !ok || row.UserID != user {
		return nil, apperr.New(http.StatusNotFound, conversationcodes.SessionNotFound, "conversation not found", nil)
	}
	copy := cloneSession(row)
	return &copy, nil
}

func (f *Fake) ListOwned(user string, activeOnly bool) ([]api.SessionRecord, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()

	rows := make([]api.SessionRecord, 0)
	for _, row := range f.sessions {
		if row.UserID == user && (!activeOnly || isActive(row.Status)) {
			rows = append(rows, cloneSession(row))
		}
	}
	slices.SortFunc(rows, func(left, right api.SessionRecord) int {
		if order := right.UpdatedAt.Compare(left.UpdatedAt); order != 0 {
			return order
		}
		return cmp.Compare(left.ID, right.ID)
	})
	history := 0
	return slices.DeleteFunc(rows, func(row api.SessionRecord) bool {
		if isActive(row.Status) {
			return false
		}
		history++
		return history > 200
	}), nil
}

func isActive(status string) bool {
	return status == statusStarting || status == statusRunning ||
		status == statusClosing
}

func (f *Fake) Messages(id, user string) ([]api.Message, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	if _, err := f.require(id, user); err != nil {
		return nil, err
	}
	return cloneMessages(f.messages[id]), nil
}

func (f *Fake) ReadMessagePage(id, user, before string, limit int) ([]api.Message, bool, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()

	if _, err := f.require(id, user); err != nil {
		return []api.Message{}, false, err
	}
	history := f.messages[id]
	if before != "" {
		cursor := slices.IndexFunc(history, func(row api.Message) bool { return row.ID == before })
		if cursor < 0 {
			return []api.Message{}, false, nil
		}
		history = history[:cursor]
	}
	limit = min(max(limit, 2), 100)
	hasOlder := len(history) > limit
	if hasOlder {
		history = history[len(history)-limit:]
		if history[0].Role == roleAssistant {
			history = history[1:]
		}
	}
	return cloneMessages(history), hasOlder, nil
}

func cloneMessages(history []api.Message) []api.Message {
	rows := make([]api.Message, len(history))
	for i, row := range history {
		rows[i] = cloneMessage(row)
	}
	return rows
}

func cloneSession(row api.SessionRecord) api.SessionRecord {
	row.Repos = slices.Clone(row.Repos)
	if row.LastActiveAt != nil {
		row.LastActiveAt = new(*row.LastActiveAt)
	}
	if row.ClosedAt != nil {
		row.ClosedAt = new(*row.ClosedAt)
	}
	return row
}

func cloneMessage(row api.Message) api.Message {
	row.Files = slices.Clone(row.Files)
	row.Images = slices.Clone(row.Images)
	row.Annotations = slices.Clone(row.Annotations)
	row.Events = slices.Clone(row.Events)
	for i, event := range row.Events {
		row.Events[i] = slices.Clone(event)
	}
	row.References = slices.Clone(row.References)
	row.Questions = slices.Clone(row.Questions)
	for i := range row.Questions {
		row.Questions[i].Options = slices.Clone(row.Questions[i].Options)
	}
	row.Forms = slices.Clone(row.Forms)
	for i := range row.Forms {
		row.Forms[i].Fields = slices.Clone(row.Forms[i].Fields)
	}
	if row.Usage != nil {
		row.Usage = new(*row.Usage)
	}
	row.UsageByModel = maps.Clone(row.UsageByModel)
	if row.Execution != nil {
		row.Execution = new(*row.Execution)
	}
	return row
}
