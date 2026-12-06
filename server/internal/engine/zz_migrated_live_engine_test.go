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
func TestMigratedTextMatchesFormat_live_32(t *testing.T) {
	for _, c := range []struct{ site, old, got string }{
		{"engine/live.go:137", fmt.Sprintf("根据所附图片和标注，在页面中生成可比较的设计候选"), prompts.Text(lang.ZH, prompts.LiveAttachmentsDefaultPrompt, nil)},
		{"engine/live.go:171", "Live 会话 id 已被使用", prompts.NewError(prompts.LiveSidTaken, nil).Error()},
		{"engine/live.go:178", "整页调整不能复用元素变体会话", prompts.NewError(prompts.LiveSteerReuse, nil).Error()},
		{"engine/live.go:182", "只能重试之前未完成的采用目标", prompts.NewError(prompts.LiveAcceptRetryOnly, nil).Error()},
		{"engine/live.go:191", "指定的变体不存在", prompts.NewError(prompts.LiveVariantMissing, nil).Error()},
		{"engine/live.go:225", fmt.Errorf("还有一个未完成的 Live 变体(%s),请先采用或放弃", "s0").Error(), prompts.NewError(prompts.LiveOpenSession, prompts.Args{"Summary": "s0"}).Error()},
		{"engine/live.go:249", fmt.Sprintf("页面候选"), prompts.Text(lang.ZH, prompts.LivePageCandidates, nil)},
		{"engine/live.go:372", "当前变体不存在", prompts.NewError(prompts.LiveCurrentVariantMissing, nil).Error()},
		{"engine/live.go:384", fmt.Sprintf("## Live 上下文(仅评论)\n当前查看会话 `%s` 的变体 %d。本链接不能操作 Live:不要调用 live_update、采用或放弃变体。\n", "s0", 8), prompts.Text(lang.ZH, prompts.LiveContextCommentOnly, prompts.Args{"SID": "s0", "N": 8})},
		{"engine/live.go:425", fmt.Sprintf("请求尚未执行时已取消;可重试或关闭失败请求"), prompts.Text(lang.ZH, prompts.LiveCancelledBeforeRun, nil)},
		{"engine/live.go:485", "session_id 无效", prompts.NewError(prompts.LiveReportSidInvalid, nil).Error()},
		{"engine/live.go:489", "当前链接权限不允许操作 Live 变体", prompts.NewError(prompts.LiveReportNotAllowed, nil).Error()},
		{"engine/live.go:498", fmt.Errorf("没有 Live 会话 %s", "s0").Error(), prompts.NewError(prompts.LiveReportNoSession, prompts.Args{"SID": "s0"}).Error()},
		{"engine/live.go:502", "开始采用或修改需要当前 Chat 消息的 Live 上下文", prompts.NewError(prompts.LiveReportNeedsContext, nil).Error()},
		{"engine/live.go:509", "指定的变体不存在", prompts.NewError(prompts.LiveVariantMissing, nil).Error()},
		{"engine/live.go:512", "请先切换到要采用的变体并重新发送采用消息,以保留该变体的最终参数", prompts.NewError(prompts.LiveReportSwitchFirst, nil).Error()},
		{"engine/live.go:516", "正在采用另一个变体", prompts.NewError(prompts.LiveReportOtherAccepting, nil).Error()},
		{"engine/live.go:525", "候选生成必须报告 ready 并等待用户采用或放弃", prompts.NewError(prompts.LiveReportCandidatesReady, nil).Error()},
		{"engine/live.go:559", fmt.Sprintf("Agent 未能完成"), prompts.Text(lang.ZH, prompts.LiveAgentFailed, nil)},
		{"engine/live.go:582", "state=ready 时需要 variants(每个变体的编号与标签)", prompts.NewError(prompts.LiveReadyNeedsVariants, nil).Error()},
		{"engine/live.go:588", "页面候选已失败,请先重试修改,或放弃后重新生成", prompts.NewError(prompts.LiveCandidatesFailed, nil).Error()},
		{"engine/live.go:596", "页面候选请求的变体数量无效", prompts.NewError(prompts.LiveCandidatesCountInvalid, nil).Error()},
		{"engine/live.go:599", fmt.Errorf("页面候选需要 %d 个变体,实际报告 %d 个;请补齐后重新报告", 7, 8).Error(), prompts.NewError(prompts.LiveCandidatesCountMismatch, prompts.Args{"Want": 7, "Got": 8}).Error()},
		{"engine/live.go:602", "页面候选至少需要两个变体供用户选择", prompts.NewError(prompts.LiveCandidatesTooFew, nil).Error()},
		{"engine/live.go:649", fmt.Sprintf("整页调整已中断;可重试或关闭失败请求(保留已有改动)"), prompts.Text(lang.ZH, prompts.LiveSteerInterrupted, nil)},
		{"engine/live.go:652", fmt.Sprintf("Agent 没有报告结果,且无法检查源码中的标记"), prompts.Text(lang.ZH, prompts.LiveNoReportNoScan, nil)},
		{"engine/live.go:666", fmt.Sprintf("Agent 没有报告变体列表;可以放弃后重试"), prompts.Text(lang.ZH, prompts.LiveNoVariantList, nil)},
		{"engine/live.go:669", fmt.Sprintf("本轮已中断,没有生成变体"), prompts.Text(lang.ZH, prompts.LiveInterruptedNoVariants, nil)},
		{"engine/live.go:671", fmt.Sprintf("Agent 没有写入变体"), prompts.Text(lang.ZH, prompts.LiveNoVariantsWritten, nil)},
		{"engine/live.go:674", fmt.Sprintf("采用已中断;请检查页面和源码后再决定采用或放弃"), prompts.Text(lang.ZH, prompts.LiveAcceptInterrupted, nil)},
		{"engine/live.go:677", fmt.Sprintf("采用后源码里仍有预览标记"), prompts.Text(lang.ZH, prompts.LiveMarkersAfterAccept, nil)},
		{"engine/live.go:682", fmt.Sprintf("放弃后源码里仍有预览标记"), prompts.Text(lang.ZH, prompts.LiveMarkersAfterDiscard, nil)},
	} {
		if c.old != c.got {
			t.Errorf("%s:\n old %q\n new %q", c.site, c.old, c.got)
		}
	}
}
