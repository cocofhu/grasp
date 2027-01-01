package session

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
)

// An attempt is local to a single invocation. It never enters the creation
// digest, the stored session, the public error or a concurrent worker.
type creationAttempt struct {
	*Service
	stage  string
	reason createReason
	replay bool
}

//grasp:enum
type createReason string

const (
	workspaceNotReady     createReason = "workspace_not_ready"
	sourceProjectMismatch createReason = "source_project_mismatch"
	parentUnavailable     createReason = "parent_unavailable"
	snapshotUnavailable   createReason = "snapshot_unavailable"
	creationKeyConflict   createReason = "creation_key_conflict"
)

// The diagnostic reason is independent of the public error text.
func (s *creationAttempt) rejectCreate(reason createReason, message string) error {
	s.reason = reason
	return apperr.New(http.StatusConflict, apperr.RequestConflict, message, nil)
}

func (s *Service) Create(ctx context.Context, user string, in conversationopsapi.CreateInput) (*ConversationView, error) {
	start := time.Now()
	a := creationAttempt{Service: s, stage: "digest"}
	view, err := a.create(ctx, user, in)
	a.record(ctx, start, err)
	return view, err
}

// Side chats reserve a session without projecting its HTTP representation.
func (s *Service) reserveSession(ctx context.Context, user string, in conversationopsapi.CreateInput, digest string) (*conversationapi.Session, error) {
	start := time.Now()
	a := creationAttempt{Service: s}
	row, err := a.reserve(ctx, user, in, digest)
	a.record(ctx, start, err)
	return row, err
}

func (s *creationAttempt) record(ctx context.Context, start time.Time, err error) {
	level, outcome, reason := zerolog.InfoLevel, "created", "ok"
	if s.replay {
		outcome = "replayed"
	}
	if err != nil {
		level, outcome, reason = failureClass(err)
		if len(s.reason) != 0 {
			reason = string(s.reason)
		}
	}
	log.Ctx(ctx).WithLevel(level).Str("event", "conversation.create").
		Str("stage", s.stage).Str("outcome", outcome).Str("reason", reason).
		Int64("cost_ms", time.Since(start).Milliseconds()).Msg("conversation creation")
}

// Never pass a dependency's message or localized parameters to the logger.
func failureClass(err error) (zerolog.Level, string, string) {
	var apiErr *apperr.Error
	switch {
	case errors.Is(err, context.Canceled):
		return zerolog.InfoLevel, "canceled", "canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return zerolog.WarnLevel, "failed", "deadline"
	case errors.As(err, &apiErr) && apperr.Registered(apiErr.Code):
		if apiErr.Status >= 400 && apiErr.Status < 500 {
			return zerolog.WarnLevel, "rejected", string(apiErr.Code)
		}
		return zerolog.ErrorLevel, "failed", string(apiErr.Code)
	default:
		return zerolog.ErrorLevel, "failed", "unknown"
	}
}
