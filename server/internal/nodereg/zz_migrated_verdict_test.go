package nodereg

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
func TestMigratedTextMatchesFormat_verdict_5(t *testing.T) {
	for _, c := range []struct{ site, old, got string }{
		{"verdict.go:14", fmt.Sprintf("测试结果解析失败:无法读取 test_result.json"), prompts.Text(lang.ZH, prompts.VerdictTestResultUnreadable, nil)},
		{"verdict.go:17", fmt.Sprintf("测试未通过:%d 个用例失败,需修复后重新测试", 7), prompts.Text(lang.ZH, prompts.VerdictTestsFailed, prompts.Args{"Failed": 7})},
		{"verdict.go:29", fmt.Sprintf("评审结果无效:无法读取 review.json 或 verdict 不合法"), prompts.Text(lang.ZH, prompts.VerdictReviewInvalid, nil)},
		{"verdict.go:33", fmt.Sprintf("评审结论为 request_changes:需按评审意见修改后重新评审"), prompts.Text(lang.ZH, prompts.VerdictReviewRequestChanges, nil)},
		{"verdict.go:35", fmt.Sprintf("评审结论为 reject:方案/实现被否决,需整改后重新评审"), prompts.Text(lang.ZH, prompts.VerdictReviewReject, nil)},
	} {
		if c.old != c.got {
			t.Errorf("%s:\n old %q\n new %q", c.site, c.old, c.got)
		}
	}
}
