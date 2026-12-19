package session

import (
	"fmt"
	"net/http"

	"github.com/cocofhu/grasp/internal/apperr"
)

// ConversationError is the API error used by the Conversation service.
type ConversationError = apperr.Error

func conversationErr(status int, code apperr.Code, format string, args ...any) error {
	return apperr.New(status, code, fmt.Sprintf(format, args...), nil)
}

func conversationErrParams(status int, code apperr.Code, format string, params map[string]any, args ...any) error {
	return apperr.New(status, code, fmt.Sprintf(format, args...), params)
}

func agentNotFound(name string) error {
	return conversationErrParams(http.StatusBadRequest, apperr.AgentNotFound, "agent %q not found", map[string]any{"agent": name}, name)
}

func sessionClosed() error {
	return conversationErr(http.StatusConflict, apperr.SessionClosed, "session is closed; restart it first")
}

func modelNotInConfiguration() error {
	return apperr.NewModelNotInConfiguration()
}

func modelUnavailable() error {
	return apperr.NewModelUnavailable()
}

func reasoningEffortUnavailable() error {
	return apperr.NewReasoningEffortUnavailable()
}
