package mcp

import (
	"strings"
	"unicode/utf8"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/textutil"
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

// MCPAuditSummary keeps a searchable English rendering and the small, allow-listed
// fields a reader can translate. Arguments and result bodies stay in the payload.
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
			if tool != string(toolNameNodeComplete) {
				s.Text += " failed"
			}
			s.Text += " · " + s.Reason
		}
	}
	return s
}

func describeAuditAction(tool string, args map[string]any) MCPAuditSummary {
	action := func(key, label, detail string) MCPAuditSummary {
		detail = textutil.RedactSecrets(detail)
		return MCPAuditSummary{Text: strings.TrimSpace(label + " " + detail), Action: key, Detail: clipAuditRunes(detail, auditSummaryMaxRunes)}
	}
	switch tool {
	case string(toolNameReadArtifact):
		return action(tool, "read artifact", whitelistArg(args, "name"))
	case string(toolNameWriteArtifact):
		return action(tool, "write artifact", whitelistArg(args, "name"))
	case string(toolNameListArtifacts):
		return action(tool, "list artifacts", "")
	case string(toolNameNodeComplete):
		if st := whitelistArg(args, "status"); st != "" {
			return action("node_complete_status", "complete node ·", st)
		}
		return action(tool, "complete node", "")
	case models.ToolAskQuestion:
		return action(tool, "ask question", "")
	case models.ToolAskForm:
		return action(tool, "ask form", "")
	case string(toolNameListRunHistory):
		return action(tool, "read run history", "")
	case string(toolNameGetHistory):
		return action(tool, "read session history", "")
	case string(toolNameReadReference):
		return action(tool, "read reference", whitelistArg(args, "ref"))
	case string(toolNameGetHistoryDetail):
		return action(tool, "read history detail", whitelistArg(args, "node_id"))
	case models.ToolSetPreview:
		if label := whitelistArg(args, "label"); label != "" {
			return action("set_preview_label", "register preview ·", label)
		}
		if port := whitelistArg(args, "port"); port != "" {
			return action("set_preview_port", "register preview · port", port)
		}
		return action(tool, "register preview", "")
	case string(toolNamePageState):
		return action(tool, "read preview page", "")
	case string(toolNamePageClick):
		return action(tool, "click preview element", "")
	case string(toolNamePageInput):
		return action(tool, "fill preview input", "")
	case string(toolNamePageSelect):
		return action(tool, "select preview option", "")
	case string(toolNamePageScroll):
		return action(tool, "scroll preview page", "")
	case models.ToolUpdatePlanStatus:
		if st := whitelistArg(args, "status"); st != "" {
			return action("update_plan_status_value", "update plan status ·", st)
		}
		return action(tool, "update plan status", "")
	}
	op, stem, _ := strings.Cut(tool, "_")
	if meta, ok := auditConclusionByStem[stem]; ok {
		switch op {
		case string(auditConclusionVerbGet):
			return action(tool, "read "+meta.object, "")
		case string(auditConclusionVerbSet):
			return action(tool, "write "+meta.object, meta.artifact)
		}
	}
	return action("call", "call", tool)
}

// whitelistArg reads a single scalar from the allow-listed keys only.
func whitelistArg(args map[string]any, key string) string {
	switch key {
	case string(auditScalarArgName), string(auditScalarArgStatus), string(auditScalarArgError), string(auditScalarArgMessage), string(auditScalarArgPort), string(auditScalarArgLabel), string(auditScalarArgNodeID), string(auditScalarArgRef):
	default:
		return ""
	}
	switch v := args[key].(type) {
	case string:
		return strings.TrimSpace(v)
	case int, float64:
		return asString(v)
	default:
		return ""
	}
}

func auditShortError(args map[string]any, resultText string) string {
	if s := whitelistArg(args, "error"); s != "" {
		return clipAuditRunes(textutil.RedactSecrets(firstAuditClause(s)), auditSummaryMaxRunes)
	}
	if s := whitelistArg(args, "message"); s != "" {
		return clipAuditRunes(textutil.RedactSecrets(firstAuditClause(s)), auditSummaryMaxRunes)
	}
	return clipAuditRunes(textutil.RedactSecrets(firstAuditClause(resultText)), auditSummaryMaxRunes)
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
