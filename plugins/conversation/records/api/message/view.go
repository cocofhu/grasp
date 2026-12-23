package message

// ConversationHistoryView selects the shape of a reply history response.
//
//grasp:enum
type ConversationHistoryView string

const (
	ConversationHistoryViewUnset    ConversationHistoryView = ""
	ConversationHistoryViewSummary  ConversationHistoryView = "summary"
	ConversationHistoryViewMessages ConversationHistoryView = "messages"
)
