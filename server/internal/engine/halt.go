package engine

import (
	"github.com/rs/zerolog/log"
)

// Halt stops the priority-then-FIFO dispatcher from admitting new runs and
// prevents new StartRun/resume paths from launching workload. Drivers already
// in flight requeue their run at the next node boundary (see execute), and
// agent sandboxes keep running so the next process can reattach them.
func (e *Engine) Halt() {
	e.halt(true)
}

func (e *Engine) halt(report bool) {
	e.haltMu.Lock()
	e.halted = true
	e.haltMu.Unlock()
	if report {
		log.Info().Msg("scheduler halted")
	}
}

// Close halts admission and stops the dispatcher goroutine. Safe to call more
// than once. Tests should Close engines so leftover dispatch loops do not keep
// polling a closed *sql.DB after the case ends.
func (e *Engine) Close() { e.stopLifecycle(true) }

// Stop ends scheduling and visitor polling after admission has been drained.
func (e *Engine) Stop() { e.stopLifecycle(false) }

func (e *Engine) stopLifecycle(reportHalt bool) {
	e.lifecycleMu.Lock()
	defer e.lifecycleMu.Unlock()
	if e.stopped {
		return
	}
	e.stopped = true
	e.halt(reportHalt)
	close(e.stop)
	e.visitorTickers.Stop()
}

// IsHalted reports whether the scheduler is stopped for shutdown.
func (e *Engine) IsHalted() bool {
	e.haltMu.RLock()
	defer e.haltMu.RUnlock()
	return e.halted
}

// ActiveDrivers reports admitted executions still reaching a safe boundary.
func (e *Engine) ActiveDrivers() int { e.sem.mu.Lock(); defer e.sem.mu.Unlock(); return e.sem.cur }
