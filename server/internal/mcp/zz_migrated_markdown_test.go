package mcp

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
func TestMigratedTextMatchesFormat_markdown_90(t *testing.T) {
	for _, c := range []struct{ site, old, got string }{
		{"structured/doc.go:469", fmt.Sprintf("#### 概述\n"), prompts.Text(lang.ZH, prompts.MarkdownOverviewFirst, nil)},
		{"structured/doc.go:472", fmt.Sprintf("\n#### 工作类型\n"), prompts.Text(lang.ZH, prompts.MarkdownWorkKind, nil)},
		{"structured/doc.go:476", fmt.Sprintf("\n#### 背景\n"), prompts.Text(lang.ZH, prompts.MarkdownBackground, nil)},
		{"structured/doc.go:479", fmt.Sprintf("目标"), prompts.Text(lang.ZH, prompts.MarkdownGoals, nil)},
		{"structured/doc.go:480", fmt.Sprintf("成功指标"), prompts.Text(lang.ZH, prompts.MarkdownSuccessMetrics, nil)},
		{"structured/doc.go:481", fmt.Sprintf("范围内"), prompts.Text(lang.ZH, prompts.MarkdownInScope, nil)},
		{"structured/doc.go:482", fmt.Sprintf("不在范围内"), prompts.Text(lang.ZH, prompts.MarkdownOutOfScope, nil)},
		{"structured/doc.go:485", fmt.Sprintf("\n#### 用户画像\n"), prompts.Text(lang.ZH, prompts.MarkdownPersonas, nil)},
		{"structured/doc.go:493", fmt.Sprintf("  - [目标] %s\n", "s0"), prompts.Text(lang.ZH, prompts.MarkdownPersonaGoal, prompts.Args{"Goal": "s0"})},
		{"structured/doc.go:498", fmt.Sprintf("\n#### 用户场景\n"), prompts.Text(lang.ZH, prompts.MarkdownUserScenarios, nil)},
		{"structured/doc.go:503", fmt.Sprintf("角色: %s", "s0"), prompts.Text(lang.ZH, prompts.MarkdownScenarioActor, prompts.Args{"Text": "s0"})},
		{"structured/doc.go:506", fmt.Sprintf("触发: %s", "s0"), prompts.Text(lang.ZH, prompts.MarkdownScenarioTrigger, prompts.Args{"Text": "s0"})},
		{"structured/doc.go:509", fmt.Sprintf("流程: %s", "s0"), prompts.Text(lang.ZH, prompts.MarkdownScenarioFlow, prompts.Args{"Text": "s0"})},
		{"structured/doc.go:512", fmt.Sprintf("结果: %s", "s0"), prompts.Text(lang.ZH, prompts.MarkdownScenarioOutcome, prompts.Args{"Text": "s0"})},
		{"structured/doc.go:522", fmt.Sprintf("\n#### 功能需求\n"), prompts.Text(lang.ZH, prompts.MarkdownFunctionalRequirements, nil)},
		{"structured/doc.go:533", fmt.Sprintf("  - [场景] %s\n", "s0"), prompts.Text(lang.ZH, prompts.MarkdownRequirementScenarios, prompts.Args{"IDs": "s0"})},
		{"structured/doc.go:536", fmt.Sprintf("  - [验收] %s\n", "s0"), prompts.Text(lang.ZH, prompts.MarkdownRequirementAcceptance, prompts.Args{"Text": "s0"})},
		{"structured/doc.go:541", fmt.Sprintf("\n#### 非功能需求\n"), prompts.Text(lang.ZH, prompts.MarkdownNonFunctionalRequirements, nil)},
		{"structured/doc.go:549", fmt.Sprintf(" 〔指标: %s〕", "s0"), prompts.Text(lang.ZH, prompts.MarkdownNfrMetric, prompts.Args{"Metric": "s0"})},
		{"structured/doc.go:555", fmt.Sprintf("\n#### 外部接口\n"), prompts.Text(lang.ZH, prompts.MarkdownExternalInterfaces, nil)},
		{"structured/doc.go:575", fmt.Sprintf("\n#### 数据实体\n"), prompts.Text(lang.ZH, prompts.MarkdownDataEntities, nil)},
		{"structured/doc.go:587", fmt.Sprintf("业务规则"), prompts.Text(lang.ZH, prompts.MarkdownBusinessRules, nil)},
		{"structured/doc.go:588", fmt.Sprintf("边界与异常"), prompts.Text(lang.ZH, prompts.MarkdownEdgeCases, nil)},
		{"structured/doc.go:589", fmt.Sprintf("假设"), prompts.Text(lang.ZH, prompts.MarkdownAssumptions, nil)},
		{"structured/doc.go:590", fmt.Sprintf("依赖"), prompts.Text(lang.ZH, prompts.MarkdownDependencies, nil)},
		{"structured/doc.go:591", fmt.Sprintf("约束"), prompts.Text(lang.ZH, prompts.MarkdownConstraints, nil)},
		{"structured/doc.go:592", fmt.Sprintf("限制"), prompts.Text(lang.ZH, prompts.MarkdownLimitations, nil)},
		{"structured/doc.go:594", fmt.Sprintf("\n#### 风险\n"), prompts.Text(lang.ZH, prompts.MarkdownRisks, nil)},
		{"structured/doc.go:598", fmt.Sprintf(" — 缓解: %s", "s0"), prompts.Text(lang.ZH, prompts.MarkdownRiskMitigation, prompts.Args{"Text": "s0"})},
		{"structured/doc.go:604", fmt.Sprintf("\n#### 术语表\n"), prompts.Text(lang.ZH, prompts.MarkdownGlossary, nil)},
		{"structured/doc.go:609", fmt.Sprintf("待确认问题"), prompts.Text(lang.ZH, prompts.MarkdownOpenQuestions, nil)},
		{"structured/doc.go:688", fmt.Sprintf("\n#### 调研问题\n"), prompts.Text(lang.ZH, prompts.MarkdownResearchQuestions, nil)},
		{"structured/doc.go:692", fmt.Sprintf("  - 答:%s\n", "s0"), prompts.Text(lang.ZH, prompts.MarkdownResearchAnswer, prompts.Args{"Text": "s0"})},
		{"structured/doc.go:697", fmt.Sprintf("\n#### 发现\n"), prompts.Text(lang.ZH, prompts.MarkdownFindings, nil)},
		{"structured/doc.go:707", fmt.Sprintf("\n#### 建议\n%s\n", "s0"), prompts.Text(lang.ZH, prompts.MarkdownRecommendation, prompts.Args{"Text": "s0"})},
		{"structured/doc.go:709", fmt.Sprintf("后续任务"), prompts.Text(lang.ZH, prompts.MarkdownFollowUpTasks, nil)},
		{"structured/doc.go:710", fmt.Sprintf("参考"), prompts.Text(lang.ZH, prompts.MarkdownReferences, nil)},
		{"structured/doc.go:998", fmt.Sprintf("\n**结果**:✅ %d 通过 · ❌ %d 失败 · ⏭️ %d 跳过\n\n", 7, 8, 9), prompts.Text(lang.ZH, prompts.MarkdownTestTotals, prompts.Args{"Passed": 7, "Failed": 8, "Skipped": 9})},
		{"structured/doc.go:1015", fmt.Sprintf("\n#### 缺陷\n"), prompts.Text(lang.ZH, prompts.MarkdownDefects, nil)},
		{"structured/doc.go:1028", fmt.Sprintf("\n#### 计划贴合度\n"), prompts.Text(lang.ZH, prompts.MarkdownPlanCoverage, nil)},
		{"structured/doc.go:1043", fmt.Sprintf("(用例:%s)", "s0"), prompts.Text(lang.ZH, prompts.MarkdownCoverageCases, prompts.Args{"Cases": "s0"})},
		{"structured/doc.go:1049", fmt.Sprintf("\n#### 与计划偏差\n%s\n", "s0"), prompts.Text(lang.ZH, prompts.MarkdownVariances, prompts.Args{"Text": "s0"})},
		{"structured/doc.go:1052", fmt.Sprintf("\n#### 评估\n%s\n", "s0"), prompts.Text(lang.ZH, prompts.MarkdownAssessment, prompts.Args{"Text": "s0"})},
		{"structured/doc.go:1055", fmt.Sprintf("\n#### 测试截图(%d 张)\n", 7), prompts.Text(lang.ZH, prompts.MarkdownScreenshots, prompts.Args{"Count": 7})},
		{"structured/doc.go:1059", fmt.Sprintf("截图 %d", 7), prompts.Text(lang.ZH, prompts.MarkdownScreenshot, prompts.Args{"N": 7})},
		{"structured/doc.go:1063", fmt.Sprintf("\n在「产物」标签查看截图。\n"), prompts.Text(lang.ZH, prompts.MarkdownScreenshotsHint, nil)},
		{"structured/doc.go:1159", fmt.Sprintf("**结论**:`%s`\n\n", "s0"), prompts.Text(lang.ZH, prompts.MarkdownReviewVerdict, prompts.Args{"Verdict": "s0"})},
		{"structured/doc.go:1162", fmt.Sprintf("\n#### 评审意见\n"), prompts.Text(lang.ZH, prompts.MarkdownReviewFindings, nil)},
		{"structured/doc.go:1177", fmt.Sprintf("  - 建议:%s\n", "s0"), prompts.Text(lang.ZH, prompts.MarkdownReviewSuggestion, prompts.Args{"Text": "s0"})},
		{"structured/doc.go:1181", fmt.Sprintf("待处理项"), prompts.Text(lang.ZH, prompts.MarkdownActionItems, nil)},
		{"structured/doc.go:1263", fmt.Sprintf("\n#### 改动\n"), prompts.Text(lang.ZH, prompts.MarkdownChanges, nil)},
		{"structured/doc.go:1272", fmt.Sprintf("测试"), prompts.Text(lang.ZH, prompts.MarkdownTests, nil)},
		{"structured/doc.go:1273", fmt.Sprintf("破坏性变更"), prompts.Text(lang.ZH, prompts.MarkdownBreakingChanges, nil)},
		{"structured/doc.go:1274", fmt.Sprintf("后续"), prompts.Text(lang.ZH, prompts.MarkdownFollowUps, nil)},
		{"structured/root_cause.go:246", fmt.Sprintf("\n## 概述\n\n"), prompts.Text(lang.ZH, prompts.MarkdownRootCauseOverview, nil)},
		{"structured/root_cause.go:249", fmt.Sprintf("现象"), prompts.Text(lang.ZH, prompts.MarkdownSymptom, nil)},
		{"structured/root_cause.go:250", fmt.Sprintf("期望"), prompts.Text(lang.ZH, prompts.MarkdownExpected, nil)},
		{"structured/root_cause.go:251", fmt.Sprintf("实际"), prompts.Text(lang.ZH, prompts.MarkdownActual, nil)},
		{"structured/root_cause.go:253", fmt.Sprintf("\n## 复现步骤\n\n"), prompts.Text(lang.ZH, prompts.MarkdownReproduction, nil)},
		{"structured/root_cause.go:258", fmt.Sprintf("影响"), prompts.Text(lang.ZH, prompts.MarkdownImpact, nil)},
		{"structured/root_cause.go:259", fmt.Sprintf("根因"), prompts.Text(lang.ZH, prompts.MarkdownRootCause, nil)},
		{"structured/root_cause.go:261", fmt.Sprintf("\n## 证据\n\n"), prompts.Text(lang.ZH, prompts.MarkdownEvidence, nil)},
		{"structured/root_cause.go:267", fmt.Sprintf("\n## 已排除\n\n"), prompts.Text(lang.ZH, prompts.MarkdownRuledOut, nil)},
		{"structured/root_cause.go:273", fmt.Sprintf("\n## 促成因素\n\n"), prompts.Text(lang.ZH, prompts.MarkdownContributingFactors, nil)},
		{"structured/root_cause.go:278", fmt.Sprintf("影响范围"), prompts.Text(lang.ZH, prompts.MarkdownAffectedScope, nil)},
		{"structured/root_cause.go:279", fmt.Sprintf("因果链"), prompts.Text(lang.ZH, prompts.MarkdownCausalChain, nil)},
		{"structured/root_cause.go:281", fmt.Sprintf("\n## 图示\n\n"), prompts.Text(lang.ZH, prompts.MarkdownDiagrams, nil)},
		{"structured/root_cause.go:288", fmt.Sprintf("图 %d", 7), prompts.Text(lang.ZH, prompts.MarkdownDiagram, prompts.Args{"N": 7})},
		{"structured/preflight.go:148", fmt.Sprintf("### 环境确认\n\n"), prompts.Text(lang.ZH, prompts.MarkdownPreflight, nil)},
		{"structured/preflight.go:151", fmt.Sprintf("\n**已确认**\n"), prompts.Text(lang.ZH, prompts.MarkdownPreflightConfirmed, nil)},
		{"structured/preflight.go:153", fmt.Sprintf("\n**未确认**\n"), prompts.Text(lang.ZH, prompts.MarkdownPreflightUnconfirmed, nil)},
		{"structured/preflight.go:156", fmt.Sprintf("\n#### 字段\n"), prompts.Text(lang.ZH, prompts.MarkdownPreflightFields, nil)},
		{"structured/preflight.go:175", fmt.Sprintf("未决项"), prompts.Text(lang.ZH, prompts.MarkdownUnresolved, nil)},
		{"structured/merge_request.go:113", fmt.Sprintf("\n#### 合并请求\n"), prompts.Text(lang.ZH, prompts.MarkdownMergeRequests, nil)},
		{"structured/merge_request.go:139", fmt.Sprintf("链接"), prompts.Text(lang.ZH, prompts.MarkdownLink, nil)},
		{"plan.go:679", fmt.Sprintf("#### 设计区\n\n"), prompts.Text(lang.ZH, prompts.MarkdownPlanDesign, nil)},
		{"plan.go:767", fmt.Sprintf("#### 任务\n\n"), prompts.Text(lang.ZH, prompts.MarkdownPlanTasks, nil)},
		{"plan.go:786", fmt.Sprintf(" _(进行中)_"), prompts.Text(lang.ZH, prompts.MarkdownPlanInProgress, nil)},
		{"plan.go:788", fmt.Sprintf(" _(待办)_"), prompts.Text(lang.ZH, prompts.MarkdownPlanTodo, nil)},
		{"plan_coverage.go:42", fmt.Sprintf("计划贴合度校验失败:无法解析 test_result.json"), prompts.Text(lang.ZH, prompts.MarkdownCoverageUnparsable, nil)},
		{"plan_coverage.go:45", fmt.Sprintf("计划贴合度校验失败:缺少 plan_coverage(有计划叶子时必填)"), prompts.Text(lang.ZH, prompts.MarkdownCoverageMissing, nil)},
		{"plan_coverage.go:62", fmt.Sprintf("计划贴合度校验失败:plan_coverage 存在空 plan_id"), prompts.Text(lang.ZH, prompts.MarkdownCoverageEmptyID, nil)},
		{"plan_coverage.go:65", fmt.Sprintf("计划贴合度校验失败:未知 plan_id %s", "s0"), prompts.Text(lang.ZH, prompts.MarkdownCoverageUnknownID, prompts.Args{"ID": "s0"})},
		{"plan_coverage.go:68", fmt.Sprintf("计划贴合度校验失败:重复 plan_id %s", "s0"), prompts.Text(lang.ZH, prompts.MarkdownCoverageDuplicateID, prompts.Args{"ID": "s0"})},
		{"plan_coverage.go:72", fmt.Sprintf("计划贴合度校验失败:%s 未通过(passed≠true)", "s0"), prompts.Text(lang.ZH, prompts.MarkdownCoverageNotPassed, prompts.Args{"ID": "s0"})},
		{"plan_coverage.go:75", fmt.Sprintf("计划贴合度校验失败:%s 的 evidence 为空", "s0"), prompts.Text(lang.ZH, prompts.MarkdownCoverageNoEvidence, prompts.Args{"ID": "s0"})},
		{"plan_coverage.go:89", fmt.Sprintf("计划贴合度校验失败:未覆盖计划叶子 %s", "s0"), prompts.Text(lang.ZH, prompts.MarkdownCoverageUncovered, prompts.Args{"IDs": "s0"})},
		{"plan_coverage.go:106", fmt.Sprintf("计划贴合度校验失败:%s 关联的用例「%s」不存在于 cases", "s0", "s1"), prompts.Text(lang.ZH, prompts.MarkdownCoverageCaseMissing, prompts.Args{"ID": "s0", "Case": "s1"})},
		{"plan_coverage.go:109", fmt.Sprintf("计划贴合度校验失败:%s 关联的用例「%s」未通过(%s)", "s0", "s1", "s2"), prompts.Text(lang.ZH, prompts.MarkdownCoverageCaseFailed, prompts.Args{"ID": "s0", "Case": "s1", "Status": "s2"})},
		{"plan_coverage.go:113", fmt.Sprintf("计划贴合度校验失败:%s 未关联任何用例(plan_coverage.cases 必填)", "s0"), prompts.Text(lang.ZH, prompts.MarkdownCoverageNoCases, prompts.Args{"ID": "s0"})},
	} {
		if c.old != c.got {
			t.Errorf("%s:\n old %q\n new %q", c.site, c.old, c.got)
		}
	}
}
