package engine

import (
	"testing"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
)

func TestCardTitleForNodeRef(t *testing.T) {
	c := &execCtx{graph: models.Graph{Nodes: []models.Node{
		{ID: "n1", Label: "节点A"},
		{ID: "n2", Label: "  "},
	}}}
	for _, tc := range []struct {
		lang      lang.Tag
		key, want string
	}{
		{lang.ZH, "plan", "计划 · 节点A"},
		{lang.EN, "plan", "Plan · 节点A"},
		{lang.ZH, "content", "节点A · 文本输出"},
		{lang.EN, "content", "节点A · Text output"},
		{lang.EN, "page", "Web preview · 节点A"},
		{lang.EN, "other", "节点A · other"},
	} {
		if got := cardTitleForNodeRef(tc.lang, c, outputSourceRef{nodeID: "n1", outputKey: tc.key}); got != tc.want {
			t.Errorf("%s %s: %q, want %q", tc.lang, tc.key, got, tc.want)
		}
	}
	for key := range outputKeyTitles {
		if got := cardTitleForNodeRef(lang.EN, c, outputSourceRef{nodeID: "n1", outputKey: key}); got == "节点A · "+key {
			t.Errorf("%s has no title of its own", key)
		}
	}
	if got := cardTitleForNodeRef(lang.ZH, c, outputSourceRef{nodeID: "n2", outputKey: "x"}); got != "n2 · x" {
		t.Fatalf("blank label: %q", got)
	}
	if got := eNodeLabel(c, "missing"); got != "missing" {
		t.Fatalf("missing label: %q", got)
	}
}
