package mcp

import (
	"fmt"
	"testing"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
)

var _ = fmt.Sprintf

// The Chinese entries render exactly what the replaced format strings did.
func TestMigratedTextMatchesFormat_mcp_49(t *testing.T) {
	for _, c := range []struct{ site, old, got string }{
		{"outcome.go:433", fmt.Sprintf("status 必须是 success 或 failed"), prompts.Text(lang.ZH, prompts.McpStatusInvalid, nil)},
		{"outcome.go:514", fmt.Sprintf("缺少 handoff:本节点的下游是 %s,无论 success 还是 failed 都必须在 handoff 里给下游写交接说明(做了什么、结果在哪、下游要注意什么;失败时写清卡在哪、下游如何接手)", "s0"), prompts.Text(lang.ZH, prompts.McpHandoffMissing, prompts.Args{"Targets": "s0"})},
		{"outcome.go:517", fmt.Sprintf("handoff 过长(%d 字),请精简到 %d 字以内,细节放进产物", 7, 8), prompts.Text(lang.ZH, prompts.McpHandoffTooLong, prompts.Args{"Runes": 7, "Max": 8})},
		{"tools.go:112", fmt.Sprintf("node_complete failed: 当前无活跃节点"), prompts.Text(lang.ZH, prompts.McpNodeCompleteNoActiveNode, nil)},
		{"tools.go:131", fmt.Sprintf("outcome 未被接受"), prompts.Text(lang.ZH, prompts.McpOutcomeNotAccepted, nil)},
		{"tools.go:149", fmt.Sprintf("ok: 已记录失败标记(%s)", "s0"), prompts.Text(lang.ZH, prompts.McpNodeCompleteFailedOk, prompts.Args{"Error": "s0"})},
		{"tools.go:155", fmt.Sprintf("ok: 已记录完成标记(%s)", "s0"), prompts.Text(lang.ZH, prompts.McpNodeCompleteOk, prompts.Args{"Summary": "s0"})},
		{"tools_structured.go:16", fmt.Sprintf("本 Agent 声明了根因产物,写入需求时 work_kind 必填(bug|feature|other)"), prompts.Text(lang.ZH, prompts.McpWorkKindRequired, nil)},
		{"tools_structured.go:19", fmt.Sprintf("ok: 已写入需求(%d 目标 / %d 条功能需求)", 7, 8), prompts.Text(lang.ZH, prompts.McpClarifiedRequirementOk, prompts.Args{"Goals": 7, "Requirements": 8})},
		{"tools_structured.go:31", fmt.Sprintf("ok: 已写入调研(%d 问 / %d 发现)", 7, 8), prompts.Text(lang.ZH, prompts.McpResearchOk, prompts.Args{"Questions": 7, "Findings": 8})},
		{"tools_structured.go:40", fmt.Sprintf("工作类型为 %s,不能写入 root_cause.json", "s0"), prompts.Text(lang.ZH, prompts.McpRootCauseNotBug, prompts.Args{"WorkKind": "s0"})},
		{"tools_structured.go:45", fmt.Sprintf("ok: 已写入根因报告(%d 证据 / %d 图)", 7, 8), prompts.Text(lang.ZH, prompts.McpRootCauseOk, prompts.Args{"Evidence": 7, "Diagrams": 8})},
		{"tools_structured.go:61", fmt.Sprintf("ok: 已写入测试结果(✅%d ❌%d ⏭️%d)", 7, 8, 9), prompts.Text(lang.ZH, prompts.McpTestResultOk, prompts.Args{"Passed": 7, "Failed": 8, "Skipped": 9})},
		{"tools_structured.go:68", fmt.Sprintf("ok: 已写入评审(结论 %s,%d 条意见)", "s0", 8), prompts.Text(lang.ZH, prompts.McpReviewOk, prompts.Args{"Verdict": "s0", "Findings": 8})},
		{"tools_structured.go:75", fmt.Sprintf("ok: 已写入实现结果"), prompts.Text(lang.ZH, prompts.McpImplementationResultOk, nil)},
		{"tools_structured.go:82", fmt.Sprintf("ok: 已写入合并请求(%d 个仓库)", 7), prompts.Text(lang.ZH, prompts.McpMergeRequestOk, prompts.Args{"Repos": 7})},
		{"tools_structured.go:89", fmt.Sprintf("ok: 已写入环境确认(%d 个字段)", 7), prompts.Text(lang.ZH, prompts.McpPreflightOk, prompts.Args{"Fields": 7})},
		{"tools_structured.go:127", fmt.Sprintf("%s failed: 尚无 %s", "s0", "s1"), prompts.Text(lang.ZH, prompts.McpProductMissing, prompts.Args{"Tool": "s0", "Name": "s1"})},
		{"tools_plan.go:30", fmt.Sprintf("ok: 已写入计划(%d 个大目标 / %d 个小目标)", 7, 8), prompts.Text(lang.ZH, prompts.McpPlanOk, prompts.Args{"Goals": 7, "Subgoals": 8})},
		{"tools_plan.go:43", fmt.Sprintf("get_plan failed: 尚无计划(plan.json)"), prompts.Text(lang.ZH, prompts.McpGetPlanMissing, nil)},
		{"tools_plan.go:63", fmt.Sprintf("update_plan_status failed: status 须为 pending|in_progress|done"), prompts.Text(lang.ZH, prompts.McpPlanStatusInvalid, nil)},
		{"tools_plan.go:67", fmt.Sprintf("update_plan_status failed: 尚无计划(plan.json)"), prompts.Text(lang.ZH, prompts.McpPlanStatusNoPlan, nil)},
		{"tools_plan.go:71", fmt.Sprintf("update_plan_status failed: 计划解析失败"), prompts.Text(lang.ZH, prompts.McpPlanStatusUnparsable, nil)},
		{"tools_plan.go:74", fmt.Sprintf("update_plan_status failed: 未找到计划项 id=%s", "s0"), prompts.Text(lang.ZH, prompts.McpPlanStatusUnknownItem, prompts.Args{"ID": "s0"})},
		{"tools_plan.go:87", fmt.Sprintf("ok: 已更新 %s=%s;剩余未完成 %d 项", "s0", "s1", 9), prompts.Text(lang.ZH, prompts.McpPlanStatusOk, prompts.Args{"ID": "s0", "Status": "s1", "Remaining": 9})},
		{"tools_preview.go:22", fmt.Sprintf("set_preview failed: 必须恰好提供 port 或 url 之一"), prompts.Text(lang.ZH, prompts.McpPreviewPortOrURL, nil)},
		{"tools_preview.go:31", fmt.Sprintf("ok: 外部 URL 预览已注册: %s", "s0"), prompts.Text(lang.ZH, prompts.McpPreviewURLOk, prompts.Args{"URL": "s0"})},
		{"tools_preview.go:58", fmt.Sprintf("set_artifact_preview failed: 产物不存在: %s", "s0"), prompts.Text(lang.ZH, prompts.McpArtifactPreviewMissing, prompts.Args{"Name": "s0"})},
		{"tools_preview.go:72", fmt.Sprintf("set_artifact_preview failed: Solo 产物预览不可用"), prompts.Text(lang.ZH, prompts.McpArtifactPreviewSoloUnavailable, nil)},
		{"tools_preview.go:74", fmt.Sprintf("ok: 已设置产物预览 %q", "q\"0"), prompts.Text(lang.ZH, prompts.McpArtifactPreviewOk, prompts.Args{"Name": "q\"0"})},
		{"tools_interaction.go:18", fmt.Sprintf("ask_question 仅在被授予该工具的 Agent 或复审阶段可用;请直接给出结论。"), prompts.Text(lang.ZH, prompts.McpAskQuestionUnavailable, nil)},
		{"tools_interaction.go:22", fmt.Sprintf("ask_question failed: 'questions' 为空或格式不正确"), prompts.Text(lang.ZH, prompts.McpAskQuestionInvalid, nil)},
		{"tools_interaction.go:25", fmt.Sprintf("ok: 已记录 %d 个问题并展示给用户。请结束本轮回复,等待用户在界面完成选择后再继续。", 7), prompts.Text(lang.ZH, prompts.McpAskQuestionOk, prompts.Args{"Count": 7})},
		{"tools_interaction.go:38", fmt.Sprintf("ask_form failed: 'fields' 为空或格式不正确(每项需要 name+label; type 仅 text|url)"), prompts.Text(lang.ZH, prompts.McpAskFormInvalid, nil)},
		{"tools_interaction.go:45", fmt.Sprintf("ok: 已记录表单(%d 个字段)并展示给用户。请结束本轮回复,等待用户填写后再继续。", 7), prompts.Text(lang.ZH, prompts.McpAskFormOk, prompts.Args{"Fields": 7})},
		{"tools_history.go:9", fmt.Sprintf("list_run_history failed: 历史不可用"), prompts.Text(lang.ZH, prompts.McpRunHistoryUnavailable, nil)},
		{"tools_history.go:28", fmt.Sprintf("get_history_detail failed: 历史不可用"), prompts.Text(lang.ZH, prompts.McpHistoryDetailUnavailable, nil)},
		{"tools_artifact.go:32", fmt.Sprintf("write_artifact failed: preflight.json 只能通过 set_preflight 写入,不能用 write_artifact 伪造"), prompts.Text(lang.ZH, prompts.McpPreflightWriteForbidden, nil)},
		{"host.go:607", fmt.Sprintf("upload_image_artifact: content 不能为空"), prompts.Text(lang.ZH, prompts.McpImageUploadEmpty, nil)},
		{"host.go:611", fmt.Sprintf("upload_image_artifact: content 不是合法 base64"), prompts.Text(lang.ZH, prompts.McpImageUploadNotBase64, nil)},
		{"host.go:614", fmt.Sprintf("upload_image_artifact: 只接受图片，检测到 %s；HTML/文本产物请改用 write_artifact", "s0"), prompts.Text(lang.ZH, prompts.McpImageUploadNotImage, prompts.Args{"MIME": "s0"})},
		{"schemas.go:105", fmt.Sprintf("%s failed: 当前 Agent 未被授权读取产物 %s(在 Agent 能力的「可读产物」中添加)", "s0", "s1"), prompts.Text(lang.ZH, prompts.McpReadDenied, prompts.Args{"Tool": "s0", "Name": "s1"})},
		{"schemas.go:110", fmt.Sprintf("%s 不可用:当前 Agent 未声明产物 %s(在 Agent 能力的「写产物」中添加)。", "s0", "s1"), prompts.Text(lang.ZH, prompts.McpToolDeniedProduct, prompts.Args{"Tool": "s0", "Product": "s1"})},
		{"schemas.go:112", fmt.Sprintf("%s 不可用:当前 Agent 未被授予该工具(在 Agent 能力的「工具」中添加)。", "s0"), prompts.Text(lang.ZH, prompts.McpToolDenied, prompts.Args{"Tool": "s0"})},
		{"artifact_kind.go:81", fmt.Sprintf("产物 %q 期望 kind=%q，不能使用 image；图片请改用沙箱 `artifact-upload` 上传，不要经 write_artifact 写入", "q\"0", "q\"1"), prompts.Text(lang.ZH, prompts.McpArtifactKindImageReserved, prompts.Args{"Name": "q\"0", "Expected": "q\"1"})},
		{"artifact_kind.go:86", fmt.Sprintf("write_artifact 禁止 kind=image（name=%q）；图片请改用沙箱 `artifact-upload` 上传", "q\"0"), prompts.Text(lang.ZH, prompts.McpArtifactKindImageForbidden, prompts.Args{"Name": "q\"0"})},
		{"artifact_kind.go:93", fmt.Sprintf("产物 %q 期望 kind=%q，收到 %q", "q\"0", "q\"1", "q\"2"), prompts.Text(lang.ZH, prompts.McpArtifactKindMismatch, prompts.Args{"Name": "q\"0", "Expected": "q\"1", "Kind": "q\"2"})},
		{"artifact_kind.go:104", fmt.Sprintf("产物名不能为空"), prompts.Text(lang.ZH, prompts.McpArtifactNameEmpty, nil)},
		{"artifact_kind.go:107", fmt.Sprintf("产物 %q 为平台保留名(期望 kind=%q),不能作为截图上传;请使用自动生成的截图文件名", "q\"0", "q\"1"), prompts.Text(lang.ZH, prompts.McpScreenshotReservedName, prompts.Args{"Name": "q\"0", "Expected": "q\"1"})},
	} {
		if c.old != c.got {
			t.Errorf("%s:\n old %q\n new %q", c.site, c.old, c.got)
		}
	}
}
