package mcp

import (
	"encoding/json"
	"strings"
	"unicode/utf8"

	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	"github.com/cocofhu/grasp/plugins/identity/audit/api/redact"
)

const auditSummaryMaxRunes = 80

type MCPAuditSummary struct {
	Text   string
	Action string
	Detail string
	Reason string
}

func DescribeMCPAudit(tool string, args map[string]any, resultText string, isError bool) MCPAuditSummary {
	tool = strings.TrimSpace(strings.TrimPrefix(tool, "mcp/"))
	if tool == "" {
		tool = "unknown"
	}
	s := describeAuditAction(tool, args)
	if isError {
		s.Reason = auditShortError(args, resultText)
		if s.Reason != "" {
			s.Text += " failed"
			s.Text += " · " + s.Reason
		}
	}
	return s
}

func describeAuditAction(tool string, args map[string]any) MCPAuditSummary {
	action := func(key, label, detail string) MCPAuditSummary {
		detail = redact.RedactSecrets(detail)
		return MCPAuditSummary{Text: strings.TrimSpace(label + " " + detail), Action: key, Detail: clipAuditRunes(detail, auditSummaryMaxRunes)}
	}
	switch tool {
	case string(toolNameGetArtifact):
		detail := whitelistArg(args, "artifact_id")
		if detail == "" {
			detail = whitelistArg(args, "ref")
		}
		return action(tool, "get artifact", detail)
	case string(toolNameRegisterArtifact):
		return action(tool, "register artifact", whitelistArg(args, "name"))
	case string(toolNameListArtifacts):
		return action(tool, "list artifacts", "")
	case grantsapi.ToolAskQuestion:
		return action(tool, "ask question", "")
	case grantsapi.ToolAskForm:
		return action(tool, "ask form", "")
	case string(toolNameGetHistory):
		return action(tool, "read session history", "")
	case string(toolNameReadReference):
		return action(tool, "read reference", whitelistArg(args, "ref"))
	case grantsapi.ToolSetPreview:
		if label := whitelistArg(args, "label"); label != "" {
			return action("set_preview_label", "register preview ·", label)
		}
		if port := whitelistArg(args, "port"); port != "" {
			return action("set_preview_port", "register preview · port", port)
		}
		return action(tool, "register preview", "")
	case grantsapi.ToolCreateSession, grantsapi.ToolListSessions, grantsapi.ToolSendMessage, grantsapi.ToolGetMessages, grantsapi.ToolListHandoffTargets, string(grantsapi.WorkspaceToolCreate), string(grantsapi.WorkspaceToolHandoff):
		return action(tool, tool, "")
	}
	return action("call", "call", tool)
}

// whitelistArg reads a single scalar from the allow-listed keys only.
func whitelistArg(args map[string]any, key string) string {
	switch key {
	case string(auditScalarArgID), string(auditScalarArgName), string(auditScalarArgStatus), string(auditScalarArgError), string(auditScalarArgMessage), string(auditScalarArgPort), string(auditScalarArgLabel), string(auditScalarArgRef):
	default:
		return ""
	}
	switch v := args[key].(type) {
	case string:
		return strings.TrimSpace(v)
	case int, float64, json.Number:
		return asString(v)
	default:
		return ""
	}
}

func auditShortError(args map[string]any, resultText string) string {
	reason := whitelistArg(args, "error")
	if reason == "" {
		reason = whitelistArg(args, "message")
	}
	if reason == "" {
		reason = resultText
	}
	return clipAuditRunes(firstAuditClause(reason), auditSummaryMaxRunes)
}

func firstAuditClause(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	// Never treat a large JSON/HTML body as a reason.
	if looksLikeAuditBlob(s) {
		return ""
	}
	s = redact.RedactSecrets(s)
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	if i := strings.Index(s, "failed: "); i >= 0 {
		s = strings.TrimSpace(s[i+len("failed: "):])
	}
	if i := strings.IndexAny(s, "。"); i >= 0 {
		s = strings.TrimSpace(s[:i])
	} else if i := strings.Index(s, ". "); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	return s
}

func looksLikeAuditBlob(s string) bool {
	if utf8.RuneCountInString(s) < 160 {
		return false
	}
	trim := strings.TrimSpace(s)
	if strings.HasPrefix(trim, "{") || strings.HasPrefix(trim, "[") || strings.HasPrefix(trim, "<") {
		return true
	}
	return utf8.RuneCountInString(s) > 400
}

func clipAuditRunes(s string, max int) string {
	s = strings.TrimSpace(s)
	if s == "" || max <= 0 {
		return s
	}
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	runes := []rune(s)
	return string(runes[:max]) + "…"
}
