package mcp

// toolName identifies the built-in tools recognized by MCP dispatch and logging.
//
//grasp:enum
type toolName string

const (
	toolNameGetArtifact      toolName = "get_artifact"
	toolNameRegisterArtifact toolName = "register_artifact"
	toolNameListArtifacts    toolName = "list_artifacts"
	toolNameGetHistory       toolName = "get_history"
	toolNameReadReference    toolName = "read_reference"
	toolNameSendArtifact     toolName = "send_artifact"
	toolNameSendFile         toolName = "send_file"
)

// auditScalarArg identifies a scalar allowed in an audit summary.
//
//grasp:enum
type auditScalarArg string

const (
	auditScalarArgID      auditScalarArg = "artifact_id"
	auditScalarArgName    auditScalarArg = "name"
	auditScalarArgStatus  auditScalarArg = "status"
	auditScalarArgError   auditScalarArg = "error"
	auditScalarArgMessage auditScalarArg = "message"
	auditScalarArgPort    auditScalarArg = "port"
	auditScalarArgLabel   auditScalarArg = "label"
	auditScalarArgRef     auditScalarArg = "ref"
)

// rpcMethod identifies requests and notifications handled by the MCP JSON-RPC endpoint.
//
//grasp:enum
type rpcMethod string

const (
	rpcMethodInitialize               rpcMethod = "initialize"
	rpcMethodPing                     rpcMethod = "ping"
	rpcMethodNotificationsInitialized rpcMethod = "notifications/initialized"
	rpcMethodNotificationsCancelled   rpcMethod = "notifications/cancelled"
	rpcMethodToolsList                rpcMethod = "tools/list"
	rpcMethodToolsCall                rpcMethod = "tools/call"
)
