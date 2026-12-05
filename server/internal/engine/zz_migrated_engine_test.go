package engine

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
func TestMigratedTextMatchesFormat_engine_9(t *testing.T) {
	for _, c := range []struct{ site, old, got string }{
		{"node_agent.go:231", fmt.Sprintf("验证全部通过"), prompts.Text(lang.ZH, prompts.EngineVerdictPassed, nil)},
		{"node_agent.go:240", fmt.Sprintf("\n\n---\n**验证未通过**:%s", "s0"), prompts.Text(lang.ZH, prompts.EngineVerdictFailedAppendix, prompts.Args{"Reason": "s0"})},
		{"node_agent.go:242", fmt.Sprintf("验证未通过:%s", "s0"), prompts.Text(lang.ZH, prompts.EngineVerdictFailed, prompts.Args{"Reason": "s0"})},
		{"review.go:81", fmt.Sprintf("等待人工复审(ReAct)…"), prompts.Text(lang.ZH, prompts.EngineReviewWaiting, nil)},
		{"review.go:90", fmt.Sprintf("等待人工复审(ReAct)…"), prompts.Text(lang.ZH, prompts.EngineReviewWaiting, nil)},
		{"review.go:104", fmt.Sprintf("已生成可视化网页 %s。请在预览中取点标注要调整的元素,或直接描述修改点。", "s0"), prompts.Text(lang.ZH, prompts.EngineReviewPageReady, prompts.Args{"Page": "s0"})},
		{"review.go:110", fmt.Sprintf("如已启动预览服务,可在预览中取点标注问题元素,或直接对话说明要改哪里。"), prompts.Text(lang.ZH, prompts.EngineReviewPreviewHint, nil)},
		{"review.go:114", fmt.Sprintf("本节点产物已生成。"), prompts.Text(lang.ZH, prompts.EngineReviewProductsReady, nil)},
		{"review.go:116", fmt.Sprintf("%s\n\n---\n请审阅以上产物:可逐字段/元素标注并说明要改哪里,我会在同一沙箱里就地修改;确认无误后点「确认并流转」结束复审。", "s0"), prompts.Text(lang.ZH, prompts.EngineReviewOpening, prompts.Args{"Body": "s0"})},
	} {
		if c.old != c.got {
			t.Errorf("%s:\n old %q\n new %q", c.site, c.old, c.got)
		}
	}
}
