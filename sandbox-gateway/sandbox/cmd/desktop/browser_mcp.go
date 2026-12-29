package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"syscall"
	"time"

	"backend/internal/desktop"
)

// defaultBrowserMCP is the browser MCP the sandbox image preinstalls.
const defaultBrowserMCP = "chrome-devtools-mcp"

// runBrowserMCP starts the browser MCP after "--" (chrome-devtools-mcp by
// default) and relays stdio through desktop.BrowserProxy. "--check" only
// reports that this runtime has the proxy, so launch scripts can fall back
// to the bare MCP on older runtime bundles.
func runBrowserMCP(ctx context.Context, args []string, paths desktop.Paths, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "--check" {
		return 0
	}
	if len(args) > 0 && args[0] == "--" {
		args = args[1:]
	}
	if len(args) == 0 {
		args = []string{defaultBrowserMCP}
	}
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 5 * time.Second
	cmd.Stderr = stderr
	childIn, err := cmd.StdinPipe()
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "grasp-desktop browser-mcp:", err)
		return 1
	}
	childOut, err := cmd.StdoutPipe()
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "grasp-desktop browser-mcp:", err)
		return 1
	}
	if err := cmd.Start(); err != nil {
		_, _ = fmt.Fprintln(stderr, "grasp-desktop browser-mcp:", err)
		return 1
	}
	proxy := &desktop.BrowserProxy{Chat: os.Getenv(desktop.ChatEnv), Control: desktop.NewControlStore(paths, nil)}
	serveErr := proxy.Serve(ctx, stdin, stdout, childIn, childOut)
	_ = childIn.Close()
	waitErr := cmd.Wait()
	if serveErr != nil {
		_, _ = fmt.Fprintln(stderr, "grasp-desktop browser-mcp:", serveErr)
		return 1
	}
	var exitErr *exec.ExitError
	if errors.As(waitErr, &exitErr) {
		if code := exitErr.ExitCode(); code > 0 {
			return code
		}
		return 1
	}
	if waitErr != nil {
		_, _ = fmt.Fprintln(stderr, "grasp-desktop browser-mcp:", waitErr)
		return 1
	}
	return 0
}
