package acpchunk

// frameOp is the operation code of an ACP bridge envelope.
//
//grasp:enum
type frameOp string

const frameOpEvent frameOp = "event"

// frameType identifies the event inside an ACP bridge envelope.
//
//grasp:enum
type frameType string

const frameTypeSessionUpdate frameType = "session_update"

// chunkKind is a session update that streams a run of text.
//
//grasp:enum
type chunkKind string

const (
	chunkThought chunkKind = "agent_thought_chunk"
	chunkMessage chunkKind = "agent_message_chunk"
)

// contentType is the type of an ACP content block.
//
//grasp:enum
type contentType string

const contentText contentType = "text"
