package service

import (
	"errors"
	"strings"
)

// Operation ties a server prompt and all subsequent controls to the same
// activation. Local interactive sessions have no database owner.
type Operation struct {
	OpID  string `json:"opId"`
	Epoch int64  `json:"epoch"`
}

var ErrStaleExecution = errors.New("stale or missing execution epoch")

// advanceExecution runs under enqueueMu. An epoch names exactly one operation
// on this bridge, even between a lost connection and its recovery snapshot.
func (b *Bridge) advanceExecution(op Operation) error {
	if !strings.HasPrefix(op.OpID, "g-") {
		if op.Epoch != 0 || b.execution.Epoch != 0 {
			return ErrStaleExecution
		}
		return nil
	}
	if len(op.OpID) == 2 || op.Epoch <= 0 || op.Epoch < b.execution.Epoch || op.Epoch == b.execution.Epoch && op.OpID != b.execution.OpID {
		return ErrStaleExecution
	}
	b.execution = op
	return nil
}

// Only a prompt or a recovery observer may advance the fence. An old
// cancellation or steer cannot acquire the operation just by naming it.
func (b *Bridge) controls(op Operation) bool {
	b.enqueueMu.Lock()
	defer b.enqueueMu.Unlock()
	if b.execution.Epoch == 0 {
		return op.Epoch == 0 && !strings.HasPrefix(op.OpID, "g-")
	}
	return b.execution == op && b.admittedOps[op.OpID]
}
