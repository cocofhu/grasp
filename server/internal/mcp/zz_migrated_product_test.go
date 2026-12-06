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
func TestMigratedTextMatchesFormat_product_67(t *testing.T) {
	for _, c := range []struct{ site, old, got string }{
		{"structured/doc.go:213", fmt.Errorf("%s 至少需要 1 条", "s0").Error(), prompts.NewError(prompts.ProductListRequired, prompts.Args{"Field": "s0"}).Error()},
		{"structured/doc.go:234", fmt.Errorf("解析需求失败: %w", errors.New("w0")).Error(), prompts.NewError(prompts.ProductClarifiedRequirementParse, prompts.Args{"Err": errors.New("w0")}).Error()},
		{"structured/doc.go:241", "title 不能为空", prompts.NewError(prompts.ProductTitleRequired, nil).Error()},
		{"structured/doc.go:244", "summary 不能为空", prompts.NewError(prompts.ProductSummaryRequired, nil).Error()},
		{"structured/doc.go:247", "background 不能为空", prompts.NewError(prompts.ProductBackgroundRequired, nil).Error()},
		{"structured/doc.go:251", "work_kind 须为 bug、feature 或 other", prompts.NewError(prompts.ProductWorkKindInvalid, nil).Error()},
		{"structured/doc.go:317", fmt.Errorf("functional_requirements[%q] detail 不能为空", "q\"0").Error(), prompts.NewError(prompts.ProductRequirementDetailRequired, prompts.Args{"Title": "q\"0"}).Error()},
		{"structured/doc.go:321", fmt.Errorf("functional_requirements[%q] acceptance_criteria 至少需要 1 条", "q\"0").Error(), prompts.NewError(prompts.ProductRequirementAcceptanceRequired, prompts.Args{"Title": "q\"0"}).Error()},
		{"structured/doc.go:329", fmt.Errorf("functional_requirements[%q] priority 无效(须为 must|should|could)", "q\"0").Error(), prompts.NewError(prompts.ProductRequirementPriorityInvalid, prompts.Args{"Title": "q\"0"}).Error()},
		{"structured/doc.go:344", "functional_requirements 至少需要 1 条", prompts.NewError(prompts.ProductRequirementsRequired, nil).Error()},
		{"structured/doc.go:359", fmt.Errorf("non_functional_requirements category 无效(须为 performance|security|usability|reliability|compatibility|other)").Error(), prompts.NewError(prompts.ProductNfrCategoryInvalid, nil).Error()},
		{"structured/doc.go:379", fmt.Errorf("external_interfaces[%q] kind 无效(须为 user|system|hardware|software|communication)", "q\"0").Error(), prompts.NewError(prompts.ProductInterfaceKindInvalid, prompts.Args{"Name": "q\"0"}).Error()},
		{"structured/doc.go:386", fmt.Errorf("external_interfaces[%q] direction 无效(须为 in|out|both)", "q\"0").Error(), prompts.NewError(prompts.ProductInterfaceDirectionInvalid, prompts.Args{"Name": "q\"0"}).Error()},
		{"structured/doc.go:639", fmt.Errorf("解析调研失败: %w", errors.New("w0")).Error(), prompts.NewError(prompts.ProductResearchParse, prompts.Args{"Err": errors.New("w0")}).Error()},
		{"structured/doc.go:645", "summary 不能为空", prompts.NewError(prompts.ProductSummaryRequired, nil).Error()},
		{"structured/doc.go:670", "questions 与 findings 至少一类非空", prompts.NewError(prompts.ProductResearchEmpty, nil).Error()},
		{"structured/doc.go:788", fmt.Errorf("解析测试结果失败: %w", errors.New("w0")).Error(), prompts.NewError(prompts.ProductTestResultParse, prompts.Args{"Err": errors.New("w0")}).Error()},
		{"structured/doc.go:794", "summary 不能为空", prompts.NewError(prompts.ProductSummaryRequired, nil).Error()},
		{"structured/doc.go:811", fmt.Errorf("用例「%s」为 skipped,detail 必须写明未执行的原因", "s0").Error(), prompts.NewError(prompts.ProductSkippedCaseReason, prompts.Args{"Name": "s0"}).Error()},
		{"structured/doc.go:852", fmt.Errorf("plan_coverage %s 关联的用例「%s」不在 cases 中(须与 cases[].name 完全一致)", "s0", "s1").Error(), prompts.NewError(prompts.ProductCoverageCaseUnknown, prompts.Args{"PlanID": "s0", "Case": "s1"}).Error()},
		{"structured/doc.go:855", fmt.Errorf("plan_coverage %s 声明 passed=true,但关联用例「%s」状态为 %s;未实际通过的叶子请如实填 passed=false", "s0", "s1", "s2").Error(), prompts.NewError(prompts.ProductCoverageCaseNotPassed, prompts.Args{"PlanID": "s0", "Case": "s1", "Status": "s2"}).Error()},
		{"structured/doc.go:1121", fmt.Errorf("解析评审失败: %w", errors.New("w0")).Error(), prompts.NewError(prompts.ProductReviewParse, prompts.Args{"Err": errors.New("w0")}).Error()},
		{"structured/doc.go:1126", "summary 不能为空", prompts.NewError(prompts.ProductSummaryRequired, nil).Error()},
		{"structured/doc.go:1129", "verdict 须为 approve|approve_with_comments|request_changes|reject", prompts.NewError(prompts.ProductVerdictInvalid, nil).Error()},
		{"structured/doc.go:1230", fmt.Errorf("解析实现结果失败: %w", errors.New("w0")).Error(), prompts.NewError(prompts.ProductImplementationResultParse, prompts.Args{"Err": errors.New("w0")}).Error()},
		{"structured/doc.go:1235", "summary 不能为空", prompts.NewError(prompts.ProductSummaryRequired, nil).Error()},
		{"structured/root_cause.go:102", fmt.Errorf("解析根因报告失败: %w", errors.New("w0")).Error(), prompts.NewError(prompts.ProductRootCauseParse, prompts.Args{"Err": errors.New("w0")}).Error()},
		{"structured/root_cause.go:128", fmt.Errorf("%s 不能为空", "s0").Error(), prompts.NewError(prompts.ProductFieldRequired, prompts.Args{"Field": "s0"}).Error()},
		{"structured/root_cause.go:139", "root_cause 必须是原因说明,不能只有符号名或文件名", prompts.NewError(prompts.ProductRootCauseExplain, nil).Error()},
		{"structured/root_cause.go:152", "evidence 至少需要 1 条(含 title 与 detail)", prompts.NewError(prompts.ProductEvidenceRequired, nil).Error()},
		{"structured/root_cause.go:161", "diagrams 至少需要 1 张图", prompts.NewError(prompts.ProductDiagramsRequired, nil).Error()},
		{"structured/root_cause.go:173", fmt.Errorf("根因报告不接受字段 %q(解释原因,不承载修复或排期)", "q\"0").Error(), prompts.NewError(prompts.ProductRootCauseForbiddenField, prompts.Args{"Field": "q\"0"}).Error()},
		{"structured/root_cause.go:197", fmt.Errorf("%s.source 不能为空", "s0").Error(), prompts.NewError(prompts.ProductDiagramSourceRequired, prompts.Args{"Path": "s0"}).Error()},
		{"structured/root_cause.go:205", fmt.Errorf("%s.source mermaid 语法错误: %v", "s0", "v1").Error(), prompts.NewError(prompts.ProductDiagramMermaidInvalid, prompts.Args{"Path": "s0", "Err": "v1"}).Error()},
		{"structured/root_cause.go:215", fmt.Errorf("%s.kind 须为 flowchart|sequence|activity|chart|other", "s0").Error(), prompts.NewError(prompts.ProductRootCauseDiagramKindInvalid, prompts.Args{"Path": "s0"}).Error()},
		{"structured/root_cause.go:220", fmt.Errorf("%s 须有 title 或 caption", "s0").Error(), prompts.NewError(prompts.ProductDiagramTitleRequired, prompts.Args{"Path": "s0"}).Error()},
		{"structured/preflight.go:59", fmt.Errorf("解析环境确认失败: %w", errors.New("w0")).Error(), prompts.NewError(prompts.ProductPreflightParse, prompts.Args{"Err": errors.New("w0")}).Error()},
		{"structured/preflight.go:63", "summary 不能为空", prompts.NewError(prompts.ProductSummaryRequired, nil).Error()},
		{"structured/preflight.go:66", "confirmed 必须为 true", prompts.NewError(prompts.ProductConfirmedRequired, nil).Error()},
		{"structured/preflight.go:70", "unresolved 必须为空", prompts.NewError(prompts.ProductUnresolvedNotEmpty, nil).Error()},
		{"structured/preflight.go:81", fmt.Errorf("fields[%d] 需要非空 name 与 value", 7).Error(), prompts.NewError(prompts.ProductPreflightFieldRequired, prompts.Args{"Index": 7}).Error()},
		{"structured/preflight.go:85", fmt.Errorf("fields[%d].verification 须为 sandbox_probe|user_attested|mixed", 7).Error(), prompts.NewError(prompts.ProductPreflightVerificationInvalid, prompts.Args{"Index": 7}).Error()},
		{"structured/preflight.go:89", fmt.Errorf("fields[%d].source 须为 form|choice|chat", 7).Error(), prompts.NewError(prompts.ProductPreflightSourceInvalid, prompts.Args{"Index": 7}).Error()},
		{"structured/merge_request.go:47", fmt.Errorf("解析合并请求失败: %w", errors.New("w0")).Error(), prompts.NewError(prompts.ProductMergeRequestParse, prompts.Args{"Err": errors.New("w0")}).Error()},
		{"structured/merge_request.go:51", "summary 不能为空", prompts.NewError(prompts.ProductSummaryRequired, nil).Error()},
		{"structured/merge_request.go:54", "items 至少需要 1 条(每个有改动的仓库一条)", prompts.NewError(prompts.ProductMergeRequestItemsRequired, nil).Error()},
		{"structured/merge_request.go:72", fmt.Errorf("%s.%s 不能为空", "s0", "s1").Error(), prompts.NewError(prompts.ProductMergeRequestFieldRequired, prompts.Args{"Path": "s0", "Field": "s1"}).Error()},
		{"structured/merge_request.go:80", fmt.Errorf("%s.provider 须为 github|gitlab|other", "s0").Error(), prompts.NewError(prompts.ProductMergeRequestProviderInvalid, prompts.Args{"Path": "s0"}).Error()},
		{"structured/merge_request.go:85", fmt.Errorf("%s.state 须为 created|reused|merged|unsupported", "s0").Error(), prompts.NewError(prompts.ProductMergeRequestStateInvalid, prompts.Args{"Path": "s0"}).Error()},
		{"structured/merge_request.go:88", fmt.Errorf("%s.url 不能为空(仅 state=unsupported 时可省略)", "s0").Error(), prompts.NewError(prompts.ProductMergeRequestURLRequired, prompts.Args{"Path": "s0"}).Error()},
		{"plan.go:140", fmt.Errorf("%s.source 不能为空", "s0").Error(), prompts.NewError(prompts.ProductDiagramSourceRequired, prompts.Args{"Path": "s0"}).Error()},
		{"plan.go:150", fmt.Errorf("%s.source mermaid 语法错误: %v", "s0", "v1").Error(), prompts.NewError(prompts.ProductDiagramMermaidInvalid, prompts.Args{"Path": "s0", "Err": "v1"}).Error()},
		{"plan.go:221", fmt.Errorf("data_design.entities[%d].fields[%d].name 不能为空", 7, 8).Error(), prompts.NewError(prompts.ProductPlanFieldNameRequired, prompts.Args{"Entity": 7, "Field": 8}).Error()},
		{"plan.go:225", fmt.Errorf("data_design.entities[%d].fields[%d].type 不能为空", 7, 8).Error(), prompts.NewError(prompts.ProductPlanFieldTypeRequired, prompts.Args{"Entity": 7, "Field": 8}).Error()},
		{"plan.go:256", "data_design 实质内容须至少一张 ER 图(diagrams[] 中 kind=er)", prompts.NewError(prompts.ProductPlanErRequired, nil).Error()},
		{"plan.go:259", "data_design.entities 不能为空", prompts.NewError(prompts.ProductPlanEntitiesRequired, nil).Error()},
		{"plan.go:263", fmt.Errorf("data_design.entities[%d].fields 不能为空", 7).Error(), prompts.NewError(prompts.ProductPlanEntityFieldsRequired, prompts.Args{"Index": 7}).Error()},
		{"plan.go:297", fmt.Errorf("data_design.entities[%d] 缺少 name", 7).Error(), prompts.NewError(prompts.ProductPlanEntityNameRequired, prompts.Args{"Index": 7}).Error()},
		{"plan.go:344", fmt.Errorf("interfaces[%d] 缺少 name", 7).Error(), prompts.NewError(prompts.ProductPlanInterfaceNameRequired, prompts.Args{"Index": 7}).Error()},
		{"plan.go:371", fmt.Errorf("components[%d] 缺少 name", 7).Error(), prompts.NewError(prompts.ProductPlanComponentNameRequired, prompts.Args{"Index": 7}).Error()},
		{"plan.go:437", fmt.Errorf("解析计划失败: %w", errors.New("w0")).Error(), prompts.NewError(prompts.ProductPlanParse, prompts.Args{"Err": errors.New("w0")}).Error()},
		{"plan.go:440", "goals 不能为空", prompts.NewError(prompts.ProductPlanGoalsRequired, nil).Error()},
		{"plan.go:479", fmt.Errorf("第 %d 个大目标缺少 title", 7).Error(), prompts.NewError(prompts.ProductPlanGoalTitleRequired, prompts.Args{"Goal": 7}).Error()},
		{"plan.go:485", "计划最多支持两级(大目标→小目标),小目标下不能再有子目标", prompts.NewError(prompts.ProductPlanTooDeep, nil).Error()},
		{"plan.go:488", fmt.Errorf("大目标 g%d 的第 %d 个小目标缺少 title", 7, 8).Error(), prompts.NewError(prompts.ProductPlanSubgoalTitleRequired, prompts.Args{"Goal": 7, "Subgoal": 8}).Error()},
		{"mermaidvalidate/validate.go:38", fmt.Errorf("mermaid 语法校验需要 node: %w", errors.New("w0")).Error(), prompts.NewError(prompts.ProductMermaidNodeMissing, prompts.Args{"Err": errors.New("w0")}).Error()},
		{"mermaidvalidate/validate.go:42", fmt.Errorf("mermaid 语法校验脚本不可用: %w", errors.New("w0")).Error(), prompts.NewError(prompts.ProductMermaidScriptMissing, prompts.Args{"Err": errors.New("w0")}).Error()},
	} {
		if c.old != c.got {
			t.Errorf("%s:\n old %q\n new %q", c.site, c.old, c.got)
		}
	}
}
