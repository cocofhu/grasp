// Package messages owns the agent-loop plugin translations.
package messages

import (
	"embed"

	"github.com/cocofhu/grasp/kernel/i18n"
	agentloopcodes "github.com/cocofhu/grasp/plugins/agent-loop/api/errcodes"
)

//go:embed locales
var files embed.FS

var catalog = i18n.MustLoad(files)

var (
	ToolSpecAgentHandoff               = catalog.Key("tool_spec.agent_handoff")
	CommandAttachments                 = catalog.Key("command.attachments").WithCode(string(agentloopcodes.CommandHasAttachments))
	CommandSkill                       = catalog.Key("command.skill")
	CommandSkillRequired               = catalog.Key("command.skill_required").WithCode(string(agentloopcodes.SkillRequired))
	CommandSkillUnknown                = catalog.Key("command.skill_unknown").WithCode(string(agentloopcodes.SkillNotFound))
	HistoryExcerpt                     = catalog.Key("history.excerpt")
	HistoryLedgerHeader                = catalog.Key("history.ledger_header")
	HistoryLedgerItem                  = catalog.Key("history.ledger_item")
	HistoryLedgerOmitted               = catalog.Key("history.ledger_omitted")
	HistoryNewConversation             = catalog.Key("history.new_conversation")
	HistoryReferenceSessionUnavailable = catalog.Key("history.reference_session_unavailable")
	HistorySteer                       = catalog.Key("history.steer")
	HistorySteersOmitted               = catalog.Key("history.steers_omitted")
	HistorySummaryEmpty                = catalog.Key("history.summary_empty")
	HistorySummaryFooter               = catalog.Key("history.summary_footer")
	HistorySummaryTask                 = catalog.Key("history.summary_task")
	ReferenceBlockClose                = catalog.Key("reference.block_close")
	ReferenceBlockFull                 = catalog.Key("reference.block_full")
	ReferenceBlockIntro                = catalog.Key("reference.block_intro")
	ReferenceBlockOpen                 = catalog.Key("reference.block_open")
	ReferenceGitHubGuide               = catalog.Key("reference.github_guide")
	ReferenceIndexHeader               = catalog.Key("reference.index_header")
	ConversationAttachment             = catalog.Key("conversation.attachment")
	ConversationAttachmentResent       = catalog.Key("conversation.attachment_resent")
	ConversationRestoreHeader          = catalog.Key("conversation.restore_header")
	ConversationCompactHeader          = catalog.Key("conversation.compact_header")
	ConversationMessage                = catalog.Key("conversation.message")
	ConversationOlderOmitted           = catalog.Key("conversation.older_omitted")
	ConversationPreambleIntro          = catalog.Key("conversation.preamble_intro")
	ConversationRecentOmitted          = catalog.Key("conversation.recent_omitted")
	ConversationRoleAssistant          = catalog.Key("conversation.role_assistant")
	ConversationRoleUser               = catalog.Key("conversation.role_user")
	ConversationSandboxStartFailed     = catalog.Key("conversation.sandbox_start_failed")
	ConversationClosed                 = catalog.Key("conversation.session_closed")
	ConversationToolResult             = catalog.Key("conversation.tool_result")
	ConversationTurnLabel              = catalog.Key("conversation.turn_label")
	ConversationTurnStatus             = catalog.Key("conversation.turn_status")
	StatusSandboxGone                  = catalog.Key("status.sandbox_gone")
	StatusTurnStopped                  = catalog.Key("status.turn_stopped")
	ToolSpecSetPreview                 = catalog.Key("tool_spec.set_preview")
	ToolSpecSetPreviewLabel            = catalog.Key("tool_spec.set_preview_label")
	ToolSpecSetPreviewPath             = catalog.Key("tool_spec.set_preview_path")
	ToolSpecSetPreviewPort             = catalog.Key("tool_spec.set_preview_port")
	ToolSpecSetPreviewURL              = catalog.Key("tool_spec.set_preview_url")
)
