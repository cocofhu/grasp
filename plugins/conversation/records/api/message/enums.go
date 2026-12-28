package message

// ConversationMessageStatus records a turn result or a system command in ConversationMessage.Status.
//
//grasp:enum
type ConversationMessageStatus string

const (
	// Queued inputs are durable but have not joined the transcript.
	ConversationMessageStatusQueued         ConversationMessageStatus = "queued"
	ConversationMessageStatusUnset          ConversationMessageStatus = ""
	ConversationMessageStatusOK             ConversationMessageStatus = "ok"
	ConversationMessageStatusFailed         ConversationMessageStatus = "failed"
	ConversationMessageStatusStopped        ConversationMessageStatus = "stopped"
	ConversationMessageStatusContextNew     ConversationMessageStatus = "context_new"
	ConversationMessageStatusContextCompact ConversationMessageStatus = "context_compact"
)

// ConversationMessageRole is the speaker in ConversationMessage.Role.
//
//grasp:enum
type ConversationMessageRole string

const (
	ConversationMessageRoleUser      ConversationMessageRole = "user"
	ConversationMessageRoleAssistant ConversationMessageRole = "assistant"
	ConversationMessageRoleSystem    ConversationMessageRole = "system"
)
