package sandboxgw

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
)

// ExitInfo is the gateway's account of the sandbox container's last exit.
type ExitInfo struct {
	Reason    string    `json:"reason"`
	ExitCode  int       `json:"exitCode"`
	OOMKilled bool      `json:"oomKilled"`
	Message   string    `json:"message,omitempty"`
	Restarts  int       `json:"restarts"`
	MemoryMB  int64     `json:"memoryMB,omitempty"`
	At        time.Time `json:"at,omitempty"`
}

// Describe renders the exit for node errors and the timeline, in language l.
func (e *ExitInfo) Describe(l lang.Tag) string {
	switch {
	case e.OOMKilled && e.MemoryMB > 0:
		return prompts.Text(l, prompts.TurnExitOomLimit, prompts.Args{"MB": e.MemoryMB})
	case e.OOMKilled:
		return prompts.Text(l, prompts.TurnExitOom, nil)
	case e.Reason == "Evicted":
		return strings.TrimSpace(prompts.Text(l, prompts.TurnExitEvicted, prompts.Args{"Message": e.Message}))
	}
	return prompts.Text(l, prompts.TurnExitCode, prompts.Args{"Reason": e.Reason, "Code": e.ExitCode})
}

// ErrExitUnknown means the gateway cannot report exits (older gateway, or the
// sandbox record is gone).
var ErrExitUnknown = errors.New("gateway does not report sandbox exits")

// LastExit asks the gateway why sandbox id's container last exited; nil when
// it never has.
func (g *GatewayClient) LastExit(ctx context.Context, id string) (*ExitInfo, error) {
	var out struct {
		Exit *ExitInfo `json:"exit"`
	}
	if err := g.do(ctx, http.MethodGet, "/api/v1/sandboxes/"+id+"/exit", nil, &out); err != nil {
		if strings.Contains(err.Error(), fmt.Sprintf(": %d ", http.StatusNotFound)) {
			return nil, ErrExitUnknown
		}
		return nil, err
	}
	return out.Exit, nil
}

// ExitError wraps a chat failure with the container exit that caused it.
type ExitError struct {
	Err  error
	Exit *ExitInfo
}

func (e *ExitError) Error() string { return e.Text(lang.Default) }

// Text renders the exit and its cause in language l.
func (e *ExitError) Text(l lang.Tag) string {
	return e.Exit.Describe(l) + ": " + prompts.Message(l, e.Err)
}
func (e *ExitError) Unwrap() error { return e.Err }

var (
	exitProbeTries = 5
	exitProbeEvery = 2 * time.Second
)

// ExplainLoss attaches the container's last exit to a lost-connection error.
// Kubelet records the termination a moment after the connection drops, so it
// polls briefly; any other error, or no recorded exit, is returned unchanged.
func (s *Sandbox) ExplainLoss(ctx context.Context, err error) error {
	if s == nil || s.mgr == nil || s.mgr.gw == nil ||
		!(errors.Is(err, ErrConnClosed) || errors.Is(err, ErrChatIdle)) {
		return err
	}
	for i := 0; i < exitProbeTries; i++ {
		if i > 0 {
			select {
			case <-ctx.Done():
				return err
			case <-time.After(exitProbeEvery):
			}
		}
		pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		e, gerr := s.mgr.gw.LastExit(pctx, s.ID)
		cancel()
		if gerr != nil {
			return err
		}
		if e != nil {
			return &ExitError{Err: err, Exit: e}
		}
	}
	return err
}
