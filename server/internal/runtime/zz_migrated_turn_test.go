package runtime

import (
	"errors"
	"fmt"
	"testing"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
)

var (
	_ = lang.ZH
	_ = fmt.Sprintf
	_ = errors.New
)

// The Chinese entries render exactly what the replaced format strings did.
func TestMigratedTextMatchesFormat_turn_12(t *testing.T) {
	for _, c := range []struct{ site, old, got string }{
		{"acp_react.go:35", fmt.Sprintf("(沙箱启动失败,无法开始澄清:%s)", "s0"), prompts.Text(lang.ZH, prompts.TurnClarifyOpenFailed, prompts.Args{"Detail": "s0"})},
		{"acp_react.go:45", fmt.Sprintf("(沙箱启动失败,无法开始澄清:%s)", "s0"), prompts.Text(lang.ZH, prompts.TurnClarifyOpenFailed, prompts.Args{"Detail": "s0"})},
		{"acp_react.go:62", fmt.Sprintf("(沙箱启动失败,无法恢复澄清对话)"), prompts.Text(lang.ZH, prompts.TurnClarifyResumeFailed, nil)},
		{"acp_react.go:176", fmt.Sprintf("(模型切换失败:%s)", "s0"), prompts.Text(lang.ZH, prompts.TurnModelSwitchFailed, prompts.Args{"Detail": "s0"})},
		{"acp_react.go:181", fmt.Sprintf("(切换模型后交接上下文失败:%s)", "s0"), prompts.Text(lang.ZH, prompts.TurnModelHandoffFailed, prompts.Args{"Detail": "s0"})},
		{"acp_react.go:243", fmt.Sprintf("(澄清回复失败:%s)", "s0"), prompts.Text(lang.ZH, prompts.TurnClarifyReplyFailed, prompts.Args{"Detail": "s0"})},
		{"acp_react.go:386", fmt.Sprintf("(模型切换失败:%s)", "s0"), prompts.Text(lang.ZH, prompts.TurnModelSwitchFailed, prompts.Args{"Detail": "s0"})},
		{"acp_react.go:392", fmt.Sprintf("(切换模型后交接上下文失败:%s)", "s0"), prompts.Text(lang.ZH, prompts.TurnModelHandoffFailed, prompts.Args{"Detail": "s0"})},
		{"acp_react.go:434", fmt.Sprintf("(复审修改失败:%s)", "s0"), prompts.Text(lang.ZH, prompts.TurnReviewEditFailed, prompts.Args{"Detail": "s0"})},
		{"acp_visitor.go:36", fmt.Sprintf("(同时对话的访客已满,请稍后再试)"), prompts.Text(lang.ZH, prompts.TurnVisitorsFull, nil)},
		{"acp_visitor.go:42", fmt.Sprintf("(访客会话启动失败:%s)", "s0"), prompts.Text(lang.ZH, prompts.TurnVisitorOpenFailed, prompts.Args{"Detail": "s0"})},
		{"acp_visitor.go:90", fmt.Sprintf("(访客对话失败:%s)", "s0"), prompts.Text(lang.ZH, prompts.TurnVisitorFailed, prompts.Args{"Detail": "s0"})},
	} {
		if c.old != c.got {
			t.Errorf("%s:\n old %q\n new %q", c.site, c.old, c.got)
		}
	}
}
