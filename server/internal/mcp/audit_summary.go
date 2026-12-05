package mcp

import (
	"strings"
	"unicode/utf8"
)

const auditSummaryMaxRunes = 80

// conclusionMeta maps get_*/set_* tool stems to an object label and the
// fixed artifact name that may be appended (plan g1.2).
type conclusionMeta struct {
	object   string
	artifact string
}

var auditConclusionByStem = map[string]conclusionMeta{
	"research":              {object: "research", artifact: ResearchArtifactName},
	"root_cause":            {object: "root cause", artifact: RootCauseArtifactName},
	"clarified_requirement": {object: "clarified requirement", artifact: ClarifiedRequirementArtifactName},
	"plan":                  {object: "plan", artifact: PlanArtifactName},
	"test_result":           {object: "test result", artifact: TestResultArtifactName},
	"review":                {object: "review", artifact: ReviewArtifactName},
	"implementation_result": {object: "implementation result", artifact: ImplementationResultArtifactName},
	"merge_request":         {object: "merge request", artifact: MergeRequestArtifactName},
	"preflight":             {object: "preflight", artifact: PreflightArtifactName},
}

// FormatMCPAuditSummary builds a verb+object Summary for a newly written MCP
// audit event. It must be called with the original args (before MaskAuditPayload).
// Only whitelist keys name/status/error/message/port/label/node_id are read;
// content, the full arguments map, and resultText body must never be copied
// into the summary (resultText is only mined for a short error clause).
func FormatMCPAuditSummary(tool string, args map[string]any, resultText string, isError bool) string {
	tool = strings.TrimSpace(strings.TrimPrefix(tool, "mcp/"))
	if tool == "" {
		tool = "unknown"
	}
	base := formatMCPAuditAction(tool, args)
	if !isError {
		return base
	}
	reason := auditShortError(args, resultText)
	if tool == "node_complete" {
		if reason == "" {
			return base
		}
		return base + " · " + reason
	}
	if reason == "" {
		return base
	}
	return base + " failed · " + reason
}

func formatMCPAuditAction(tool string, args map[string]any) string {
	switch tool {
	case "read_artifact":
		return joinAudit("read artifact", whitelistArg(args, "name"))
	case "write_artifact":
		return joinAudit("write artifact", whitelistArg(args, "name"))
	case "list_artifacts":
		return "list artifacts"
	case "node_complete":
		st := whitelistArg(args, "status")
		if st == "" {
			return "complete node"
		}
		return "complete node · " + st
	case "ask_question":
		return "ask question"
	case "ask_form":
		return "ask form"
	case "list_run_history":
		return "read run history"
	case "get_history":
		return "read session history"
	case "read_reference":
		return joinAudit("read reference", whitelistArg(args, "ref"))
	case "get_history_detail":
		return joinAudit("read history detail", whitelistArg(args, "node_id"))
	case "set_preview":
		if label := whitelistArg(args, "label"); label != "" {
			return "register preview · " + label
		}
		if u := whitelistArg(args, "url"); u != "" {
			return "register preview · " + u
		}
		if port := whitelistArg(args, "port"); port != "" {
			return "register preview · port " + port
		}
		return "register preview"
	case "page_state":
		return "read preview page"
	case "page_click":
		return "click preview element"
	case "page_input":
		return "fill preview input"
	case "page_select":
		return "select preview option"
	case "page_scroll":
		return "scroll preview page"
	case "update_plan_status":
		if st := whitelistArg(args, "status"); st != "" {
			return "update plan status · " + st
		}
		return "update plan status"
	}

	if stem, ok := strings.CutPrefix(tool, "get_"); ok {
		if meta, found := auditConclusionByStem[stem]; found {
			return "read " + meta.object
		}
		return "call " + tool
	}
	if stem, ok := strings.CutPrefix(tool, "set_"); ok {
		if meta, found := auditConclusionByStem[stem]; found {
			return joinAudit("write "+meta.object, meta.artifact)
		}
		return "call " + tool
	}
	return "call " + tool
}

func joinAudit(head, extra string) string {
	extra = strings.TrimSpace(extra)
	if extra == "" {
		return head
	}
	return head + " " + extra
}

// whitelistArg reads a single scalar from the allow-listed keys only.
func whitelistArg(args map[string]any, key string) string {
	switch key {
	case "name", "status", "error", "message", "port", "label", "node_id", "ref":
	default:
		return ""
	}
	if args == nil {
		return ""
	}
	return strings.TrimSpace(asString(args[key]))
}

func auditShortError(args map[string]any, resultText string) string {
	if s := whitelistArg(args, "error"); s != "" {
		return clipAuditRunes(firstAuditClause(s), auditSummaryMaxRunes)
	}
	if s := whitelistArg(args, "message"); s != "" {
		return clipAuditRunes(firstAuditClause(s), auditSummaryMaxRunes)
	}
	return clipAuditRunes(firstAuditClause(resultText), auditSummaryMaxRunes)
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
