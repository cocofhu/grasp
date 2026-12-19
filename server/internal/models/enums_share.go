package models

// EmbedKind identifies the scope of an EmbedTicket or EmbedSession.
//
//grasp:enum
type EmbedKind string

const (
	EmbedKindConversation EmbedKind = "conversation"
)
