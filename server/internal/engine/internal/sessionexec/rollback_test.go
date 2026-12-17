package sessionexec

import (
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/models"
)

func TestRollbackBudgetUsesDistinctNodePairs(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		run := models.Run{SessionFlow: &models.RunSessionFlow{}, Graph: models.Graph{Edges: []models.Edge{
			{Source: "a:b", Target: "c", Kind: models.EdgeRollback, MaxAttempts: 1},
			{Source: "a", Target: "b:c", Kind: models.EdgeRollback, MaxAttempts: 1},
		}}}
		rollback := func(node string) bool {
			return rollbackEdge(&run, &models.Node{ID: node}, failOutlet, "failed", time.Now()) != nil
		}
		if !rollback("a:b") {
			t.Fatal("first rollback blocked")
		}
		if legacy {
			run.SessionFlow.Rollbacks = map[string]int{"a:b:c": 1}
		}
		if rollback("a:b") || !rollback("a") || rollback("a") {
			t.Fatalf("shared rollback budget (legacy=%t): %v", legacy, run.SessionFlow.Rollbacks)
		}
	}
}
