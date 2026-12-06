package mcp

// planStatus records progress on a structured plan goal or subgoal.
//
//grasp:enum
type planStatus string

const (
	planStatusPending    planStatus = "pending"
	planStatusInProgress planStatus = "in_progress"
	planStatusDone       planStatus = "done"
)

// PreviewMode selects direct HTTP access or the remote VNC preview.
//
//grasp:enum
type PreviewMode string

const (
	PreviewModeUnset  PreviewMode = ""
	PreviewModeDirect PreviewMode = "direct"
	PreviewModeVNC    PreviewMode = "vnc"
)

// toolName identifies the built-in tools recognized by MCP dispatch and logging.
//
//grasp:enum
type toolName string

const (
	toolNameNodeComplete        toolName = "node_complete"
	toolNameReadArtifact        toolName = "read_artifact"
	toolNameWriteArtifact       toolName = "write_artifact"
	toolNameListArtifacts       toolName = "list_artifacts"
	toolNameListRunHistory      toolName = "list_run_history"
	toolNameGetHistory          toolName = "get_history"
	toolNameReadReference       toolName = "read_reference"
	toolNameGetHistoryDetail    toolName = "get_history_detail"
	toolNamePageState           toolName = "page_state"
	toolNamePageClick           toolName = "page_click"
	toolNamePageInput           toolName = "page_input"
	toolNamePageSelect          toolName = "page_select"
	toolNamePageScroll          toolName = "page_scroll"
	toolNameSendFile            toolName = "send_file"
	toolNameUploadFileArtifact  toolName = "upload_file_artifact"
	toolNameSendArtifact        toolName = "send_artifact"
	toolNameUploadImageArtifact toolName = "upload_image_artifact"
)

// auditConclusionVerb is the action of an audited conclusion tool.
//
//grasp:enum
type auditConclusionVerb string

const (
	auditConclusionVerbGet auditConclusionVerb = "get"
	auditConclusionVerbSet auditConclusionVerb = "set"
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

// syntheticScopeNode identifies the synthetic MCP node used outside workflow nodes.
//
//grasp:enum
type syntheticScopeNode string

const (
	syntheticScopeNodeMCP syntheticScopeNode = "mcp"
)

// planDiagramSection identifies sections to which a plan diagram can be attached.
//
//grasp:enum
type planDiagramSection string

const (
	planDiagramSectionArchitecture planDiagramSection = "architecture"
	planDiagramSectionDataDesign   planDiagramSection = "data_design"
	planDiagramSectionInteraction  planDiagramSection = "interaction"
)
