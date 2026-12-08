package handlers

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	runmodule "github.com/cocofhu/grasp/internal/run"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/gin-gonic/gin"
)

// ConversationChain is a light, execution-ordered view of a run's node
// executions for the chat UI: GET /api/runs/:id/conversation-chain
// [?until=<nodeId>[&iteration=<n>]]. until cuts the chain after the matching
// execution (inclusive); without iteration it is that node's LAST execution.
// 404 unknown run; 400 bad iteration / iteration without until / until not in
// the chain.
func (h *Handlers) ConversationChain(c *gin.Context) {
	run, ok := h.Runs.Get(c.Param("id"))
	if !ok {
		writeError(c, errRunNotFound)
		return
	}
	until := strings.TrimSpace(c.Query("until"))
	iter := 0
	if raw := strings.TrimSpace(c.Query("iteration")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			writeLegacyError(c, apperr.New(http.StatusBadRequest, apperr.IterationInvalid, "iteration must be a positive integer", nil), "invalid_iteration", nil)
			return
		}
		if until == "" {
			writeLegacyError(c, apperr.New(http.StatusBadRequest, apperr.IterationRequiresUntil, "iteration requires until", nil), "invalid_iteration", nil)
			return
		}
		iter = n
	}
	segs, states, err := h.Runs.ConversationChain(run, until, iter)
	if err != nil {
		if errors.Is(err, runmodule.ErrChainUntilNotFound) {
			writePublicError(c, apperr.New(http.StatusBadRequest, apperr.UntilNotFound, "no such execution in the chain", nil), nil)
			return
		}
		writeError(c, err)
		return
	}
	if h.Eng != nil {
		wantKind := map[uint]bool{}
		for _, s := range segs {
			if segmentHasTask(s) {
				wantKind[s.StateRunID] = true
			}
		}
		if len(wantKind) > 0 {
			tasks := h.Eng.SegmentTasks(run, states, func(sr models.StateRun) bool { return wantKind[sr.ID] })
			for i := range segs {
				segs[i].Task = tasks[segs[i].StateRunID]
			}
		}
	}
	out := gin.H{"runId": run.ID, "status": run.Status, "segments": segs}
	if cn, ok := h.runCurrentNodes([]models.Run{run})[run.ID]; ok {
		out["currentNode"] = cn
	}
	c.JSON(http.StatusOK, out)
}

// segmentHasTask: task previews are for Agent executions only (agent /
// clarify / review / takeover); gates and non-Agent nodes never carry one.
func segmentHasTask(s runmodule.ChainSegment) bool {
	if s.NodeType != models.NodeTypeAgent {
		return false
	}
	switch s.Kind {
	case runmodule.CurrentKindAgent, runmodule.CurrentKindClarify, runmodule.CurrentKindReview, runmodule.CurrentKindTakeover:
		return true
	case runmodule.CurrentKindGate:
	}
	return false
}
