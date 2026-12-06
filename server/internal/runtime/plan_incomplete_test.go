package runtime

import (
	"fmt"
	"testing"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
)

// The Chinese text is the one ensurePlanComplete returned before it moved to
// the catalog.
func TestPlanIncompleteText(t *testing.T) {
	args := prompts.Args{"Count": 2, "Items": "g1 登录; g2 注册"}
	if got, want := prompts.Text(lang.ZH, prompts.RuntimePlanIncomplete, args), fmt.Sprintf("计划未全部完成,仍有 %d 项未完成: %s", 2, "g1 登录; g2 注册"); got != want {
		t.Fatalf("zh = %q, want %q", got, want)
	}
	if got := prompts.Text(lang.EN, prompts.RuntimePlanIncomplete, prompts.Args{"Count": 1, "Items": "g1"}); got != "the plan is not complete: 1 item is still not done: g1" {
		t.Fatalf("en = %q", got)
	}
}
