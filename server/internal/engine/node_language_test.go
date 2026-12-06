package engine

import (
	"errors"
	"testing"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/runtime"
)

func hasCode(err error, code apperr.Code) bool {
	var coded *apperr.Error
	return errors.As(err, &coded) && coded.Code == code
}

func TestPlatformTextFollowsTheNodeLanguage(t *testing.T) {
	failed := &nodeOutcome{status: "failed", err: "boom"}
	if got := platformHandoff(lang.EN, failed); got != "The upstream node failed without leaving a handoff note. Reason: boom" {
		t.Fatalf("handoff = %q", got)
	}
	if got := platformHandoff(lang.ZH, &nodeOutcome{status: "completed"}); got != "上游节点已完成,但未留下交接说明。" {
		t.Fatalf("zh handoff = %q", got)
	}
	if got := withPageSession(lang.EN, "ps-1", "go"); got != "Page session_id for this turn: ps-1 (pass it unchanged to page_* tools; do not write it into files or replies)\n\ngo" {
		t.Fatalf("page session = %q", got)
	}
	if got := withPageSession(lang.EN, "", "go"); got != "go" {
		t.Fatalf("no page session = %q", got)
	}
	out, ok := applyNodeOutcome(lang.EN, &runtime.NodeResult{}, mcp.NodeOutcome{Status: mcp.OutcomeFailed, Error: "tests red"})
	if ok || out.err != "tests red" || out.outputMd != "Node failed: tests red" {
		t.Fatalf("outcome = %+v ok=%v", out, ok)
	}
}
