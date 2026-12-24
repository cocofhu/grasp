package session

import (
	"fmt"

	apperr "github.com/cocofhu/grasp/kernel/errors"
)

// ConversationError is the API error used by the Conversation service.
type ConversationError = apperr.Error

func conversationErr(status int, code apperr.Code, format string, args ...any) error {
	return apperr.New(status, code, fmt.Sprintf(format, args...), nil)
}

func conversationErrParams(status int, code apperr.Code, format string, params map[string]any, args ...any) error {
	return apperr.New(status, code, fmt.Sprintf(format, args...), params)
}
