package engine

import (
	"errors"
	"net/http"
	"strings"

	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/runtime"
)

// ErrSandboxBusy: the node's sandbox is still running an agent turn the
// platform no longer tracks (typically one it gave up on after a timeout), so
// a confirm would queue behind it. Match with errors.Is.
var ErrSandboxBusy = errors.New("sandbox is busy")

// SandboxBusyError carries what the bridge reports as running.
type SandboxBusyError struct {
	RunningOpID string
	Desynced    bool
}

func (e *SandboxBusyError) Error() string {
	return "an Agent turn is still running in the sandbox; stop it before confirming"
}

func (e *SandboxBusyError) Is(target error) bool { return target == ErrSandboxBusy }

// errSandboxAbortFailed is returned when abortRunning was requested but the
// bridge never confirmed the cancel.
var errSandboxAbortFailed = apperr.New(http.StatusServiceUnavailable, apperr.SandboxAbortFailed, "stopping the Agent turn in the sandbox failed; the sandbox did not respond", nil)

// errConfirmTurnTimeout: the confirm turn itself was cut by a timeout (the
// sandbox watchdog or the platform idle window) before the agent wrapped up.
var errConfirmTurnTimeout = apperr.New(http.StatusGatewayTimeout, apperr.ConfirmTurnTimeout, "the confirmation turn timed out and was stopped; try confirming again", nil)

// ensureSandboxIdleForConfirm guards force confirm against a sandbox whose
// bridge is still busy while the platform FIFO is idle. With abortRunning the
// bridge's running turn is cancelled (and acknowledged) first.
func (e *Engine) ensureSandboxIdleForConfirm(runID, nodeID string, abortRunning bool) error {
	insp, ok := e.provider.(runtime.SessionBridgeInspector)
	if !ok {
		return nil
	}
	st, live := insp.SessionBridgeState(runID, nodeID)
	if !live {
		return nil
	}
	// A finished turn the bridge still echoes is not an orphan in front of confirm.
	// A client turn already inside runTurn is not that echo: dropCompletedSandboxEcho
	// leaves its Busy set (plan g1.1, review v1).
	st = e.dropCompletedSandboxEcho(runID, nodeID, st)
	if !(st.Busy || st.Desynced) {
		return nil
	}
	if !abortRunning {
		return &SandboxBusyError{RunningOpID: st.RunningOpID, Desynced: st.Desynced}
	}
	log.Warn().Str("run", runID).Str("node", nodeID).Str("running_op", st.RunningOpID).
		Bool("desynced", st.Desynced).Msg("confirm: aborting orphan sandbox turn")
	if !insp.AbortSessionTurn(runID, nodeID) {
		return errSandboxAbortFailed
	}
	return nil
}

// SandboxBridgeState exposes the bridge's view of a parked session to
// handlers (ok=false when there is no live session or no bridge support).
func (e *Engine) SandboxBridgeState(runID, nodeID string) (runtime.BridgeStatus, bool) {
	insp, ok := e.provider.(runtime.SessionBridgeInspector)
	if !ok {
		return runtime.BridgeStatus{}, false
	}
	return insp.SessionBridgeState(runID, nodeID)
}

// VisitorSandboxBridgeState exposes the bridge view for one share-link lane.
func (e *Engine) VisitorSandboxBridgeState(runID, nodeID, lane string) (runtime.BridgeStatus, bool) {
	insp, ok := e.provider.(runtime.VisitorSessionBridgeInspector)
	if !ok {
		return runtime.BridgeStatus{}, false
	}
	return insp.VisitorSessionBridgeState(runID, nodeID, lane)
}

// hasSandboxBridge reports whether the provider exposes bridge state for the
// node's own session (lane "") or a visitor lane at all. With one, a running
// turn whose session is not live yet is still connecting, so its steer
// capability is unknown rather than absent.
func (e *Engine) hasSandboxBridge(lane string) bool {
	if lane == "" {
		_, ok := e.provider.(runtime.SessionBridgeInspector)
		return ok
	}
	_, ok := e.provider.(runtime.VisitorSessionBridgeInspector)
	return ok
}

// sandboxBridgeLive republishes a session once its ACP client is reachable,
// so the steer capability it announced at connect reaches viewers now instead
// of with the agent's first output.
func (e *Engine) sandboxBridgeLive(runID, nodeID, lane string) {
	if s := e.laneSession(runID, nodeID, lane); s != nil {
		s.PublishQueueState()
		return
	}
	e.dialogueChangedLane(runID, nodeID, lane, true)
}

// attachSandboxState copies the bridge's own busy view onto a review frame so
// the dialogue UI can show an orphan-turn banner when the platform FIFO is idle.
func (e *Engine) attachSandboxState(runID, nodeID string, payload map[string]any) {
	st, ok := e.SandboxBridgeState(runID, nodeID)
	if !ok {
		if busy, _ := payload["busy"].(bool); busy && e.hasSandboxBridge("") {
			payload["sandboxSteerPending"] = true
		}
		return
	}
	// plan g1.1: on an idle replay, a normally completed assistant turn whose
	// op already matches the bridge must not be marked still running or
	// interrupted. A different running op stays so it can be aborted.
	if platformQueueIdle(payload) {
		st = e.dropCompletedSandboxEcho(runID, nodeID, st)
	}
	payload["sandboxBusy"] = st.Busy
	payload["sandboxDesynced"] = st.Desynced
	payload["sandboxSteerable"] = st.Steerable
	payload["sandboxWaiting"] = st.Waiting
	if st.RunningOpID != "" {
		payload["sandboxRunningOpId"] = st.RunningOpID
	}
}

func platformQueueIdle(payload map[string]any) bool {
	if payload == nil {
		return false
	}
	if busy, _ := payload["busy"].(bool); busy {
		return false
	}
	if payload["activeItem"] != nil {
		return false
	}
	waiting, ok := payload["waiting"]
	if !ok {
		return false
	}
	switch w := waiting.(type) {
	case int:
		return w == 0
	case int64:
		return w == 0
	case float64:
		return w == 0
	default:
		return false
	}
}

// dropCompletedSandboxEcho clears busy/desync when the bridge op is the
// assistant turn already persisted as a normal completion (plan g1.1).
func (e *Engine) dropCompletedSandboxEcho(runID, nodeID string, st runtime.BridgeStatus) runtime.BridgeStatus {
	completedOp, completed := e.latestNormallyCompletedAgentOp(runID, nodeID)
	if !sandboxEchoesCompletedTurn(st, completedOp, completed) {
		return st
	}
	st.Busy = false
	st.Desynced = false
	st.RunningOpID = ""
	return st
}

// latestNormallyCompletedAgentOp reports the newest persisted assistant reply
// when it finished normally. ok is false when the tail is a human, an
// interrupt, a handoff-only row, or empty. opID may be empty.
func (e *Engine) latestNormallyCompletedAgentOp(runID, nodeID string) (opID string, ok bool) {
	var conv models.ReactConversation
	if err := e.db.Where("run_id = ? AND node_id = ?", runID, nodeID).
		Order("iteration desc, id desc").First(&conv).Error; err != nil {
		return "", false
	}
	for i := len(conv.Messages) - 1; i >= 0; i-- {
		m := conv.Messages[i]
		if m.Role != models.ReactMessageRoleAgent {
			return "", false
		}
		if m.Handoff {
			continue
		}
		if m.Interrupted || strings.TrimSpace(m.Text) == "" {
			return "", false
		}
		return strings.TrimSpace(m.OpID), true
	}
	return "", false
}

func sandboxEchoesCompletedTurn(st runtime.BridgeStatus, completedOp string, completed bool) bool {
	// plan g1.1: the client already started the next chat. BridgeState may have
	// cleared the previous op, but this Busy is the in-flight turn, not an echo
	// of the persisted completion. Confirm must stay rejected.
	if strings.TrimSpace(st.InFlightOpID) != "" {
		return false
	}
	if !completed || !(st.Busy || st.Desynced) {
		return false
	}
	// review v1: turns still queued on the bridge have not started. Dropping
	// busy here would let confirm run ahead of them.
	if st.Waiting > 0 {
		return false
	}
	running := strings.TrimSpace(st.RunningOpID)
	done := strings.TrimSpace(st.LastDoneOpID)
	completedOp = strings.TrimSpace(completedOp)
	// review v1: an empty running op is unnamed busy/desync, not a lagging echo.
	// finishTurn writes LastDoneOpID on prompt_done, so a matching lastDone alone
	// must not clear Busy/Desynced. Only a non-empty running op that is the
	// completed message (or that same lastDone turn) is the echo.
	if running == "" {
		return false
	}
	if completedOp != "" && running == completedOp {
		return true
	}
	return done != "" && running == done && (completedOp == "" || completedOp == done)
}
