package mcp

import previewapi "github.com/cocofhu/grasp/internal/preview/api"

type PreviewMode = previewapi.PreviewMode

const (
	PreviewModeUnset  = previewapi.PreviewModeUnset
	PreviewModeDirect = previewapi.PreviewModeDirect
	PreviewModeVNC    = previewapi.PreviewModeVNC
)

// toolName identifies the built-in tools recognized by MCP dispatch and logging.
//
//grasp:enum
type toolName string

const (
	toolNameReadArtifact        toolName = "read_artifact"
	toolNameWriteArtifact       toolName = "write_artifact"
	toolNameListArtifacts       toolName = "list_artifacts"
	toolNameGetHistory          toolName = "get_history"
	toolNameReadReference       toolName = "read_reference"
	toolNameSendFile            toolName = "send_file"
	toolNameUploadFileArtifact  toolName = "upload_file_artifact"
	toolNameSendArtifact        toolName = "send_artifact"
	toolNameUploadImageArtifact toolName = "upload_image_artifact"
)

// auditScalarArg identifies a scalar allowed in an audit summary.
//
//grasp:enum
type auditScalarArg string

const (
	auditScalarArgName    auditScalarArg = "name"
	auditScalarArgStatus  auditScalarArg = "status"
	auditScalarArgError   auditScalarArg = "error"
	auditScalarArgMessage auditScalarArg = "message"
	auditScalarArgPort    auditScalarArg = "port"
	auditScalarArgLabel   auditScalarArg = "label"
	auditScalarArgNodeID  auditScalarArg = "node_id"
	auditScalarArgRef     auditScalarArg = "ref"
)

// historyArg identifies a field accepted when reading history or a reference.
//
//grasp:enum
type historyArg string

const (
	historyArgView   historyArg = "view"
	historyArgCursor historyArg = "cursor"
	historyArgLimit  historyArg = "limit"
	historyArgRef    historyArg = "ref"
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
