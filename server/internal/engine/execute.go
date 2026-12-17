package engine

import (
	"fmt"

	"github.com/cocofhu/grasp/internal/models"
)

// Broker exposes the run-update pub/sub for the WS handler.
func (e *Engine) Broker() *Broker { return e.broker }

// execCtx is the in-memory execution context, rebuildable from the DB so a
// run can resume after a service restart.
type execCtx struct {
	run         *models.Run
	graph       models.Graph
	vars        map[string]any
	nodeOutputs map[string]map[string]any
}

func (e *Engine) loadCtx(runID string) (*execCtx, error) {
	var run models.Run
	if err := e.db.First(&run, "id = ?", runID).Error; err != nil {
		return nil, err
	}
	c := &execCtx{run: &run, graph: run.Graph,
		vars: map[string]any{}, nodeOutputs: map[string]map[string]any{}}
	var vars []models.RunVariable
	if err := e.db.Where("run_id = ?", runID).Find(&vars).Error; err != nil {
		return nil, fmt.Errorf("load run variables: %w", err)
	}
	for _, v := range vars {
		c.vars[v.Name] = v.Value
	}
	// The last visit supplies each node output.
	var states []models.StateRun
	if err := e.db.Where("run_id = ?", runID).Order("iteration asc, id asc").Find(&states).Error; err != nil {
		return nil, fmt.Errorf("load run states: %w", err)
	}
	for _, s := range states {
		if s.Outputs != nil {
			c.nodeOutputs[s.NodeID] = s.Outputs
		}
	}
	return c, nil
}

func (e *Engine) evalContext(c *execCtx) EvalContext {
	return EvalContext{
		Vars: c.vars, Nodes: c.nodeOutputs,
		Artifact: func(name string) (string, bool) { return e.store.Get(c.run.ID, name) },
	}
}

// runAdmitted releases the concurrency slot on every exit.
func (e *Engine) runAdmitted(runID string) {
	defer func() {
		e.admissionMu.Lock()
		delete(e.active, runID)
		e.admissionMu.Unlock()
		e.sem.Release()
		e.signalDispatch()
	}()
	e.executeSessionRun(runID)
}
