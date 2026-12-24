package gateway

import (
	"context"
	"io"
	"strings"
	"time"

	"github.com/google/uuid"
)

func (s *Sandbox) WorkspacePath() string { return s.WorkspaceDir }

// StreamScript feeds the program on stdin and streams stdout to the caller.
func (s *Sandbox) StreamScript(ctx context.Context, interpreter, script string) (io.ReadCloser, error) {
	cmd, err := newSafeCmd(interpreter, "-s")
	if err != nil {
		return nil, err
	}
	return s.creds().streamOutput(ctx, cmd, strings.NewReader(script))
}

// ExecScriptInput runs a self-removing script from a temporary file so
// stdin remains available for a binary stream. Clean up on startup failure.
func (s *Sandbox) ExecScriptInput(ctx context.Context, timeout time.Duration, interpreter, script string, input io.Reader) error {
	file := "/tmp/grasp-script-" + uuid.NewString()
	cmd, err := newSafeCmd(interpreter, file)
	if err != nil {
		return err
	}
	err = s.WriteFileAtomic(ctx, file, []byte(script))
	if err == nil {
		_, err = s.creds().runInput(ctx, timeout, cmd, input)
	}
	if err != nil {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		_, _ = s.Exec(cleanup, 2*time.Second, "rm", "-f", "--", file)
	}
	return err
}
