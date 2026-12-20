package daemon

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"
)

// OpenSSH inetd mode keeps authorization, host keys and the installed SSH
// policy intact. The child receives one stream and never opens port 22.
func serveSSH(ctx context.Context) (func(net.Conn), func(), error) {
	if _, err := exec.LookPath("/usr/sbin/sshd"); err != nil {
		return nil, nil, err
	}
	return func(c net.Conn) {
		cmd := exec.CommandContext(ctx, "/usr/sbin/sshd", "-i", "-e")
		cmd.Stdout = c
		cmd.Stderr = os.Stderr
		in, err := cmd.StdinPipe()
		if err != nil {
			return
		}
		defer func() { _ = in.Close() }()
		if err = cmd.Start(); err != nil {
			return
		}
		copied := make(chan struct{})
		go func() {
			_, _ = io.Copy(in, c)
			_ = in.Close()
			close(copied)
		}()
		_ = cmd.Wait()
		_ = c.Close()
		<-copied
	}, nil, nil
}

// The editor belongs to the project, not a Server replica or browser tab.
// A new private directory on restart avoids unlinking a live instance.
type editor struct {
	ctx    context.Context
	dir    string
	mu     sync.Mutex
	wg     sync.WaitGroup
	socket string
}

func (e *editor) start() (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.socket != "" {
		return e.socket, nil
	}
	if err := e.ctx.Err(); err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp(e.dir, "ide-")
	if err != nil {
		return "", err
	}
	socket := filepath.Join(dir, "ide.sock")
	cmd := exec.CommandContext(e.ctx, "code-server", "--socket", socket, "--socket-mode", "0600", "--session-socket", filepath.Join(dir, "session.sock"), "--vscode-option", "agent-host-path="+filepath.Join(dir, "agent.sock"), os.Getenv("WORKSPACE_DIR"))
	// Keep editor helpers outside the workspace activity scan. The workspace
	// argument still selects the project for the editor and its terminals.
	cmd.Dir = dir
	cmd.Stderr = os.Stderr
	cmd.Stdout = os.Stdout
	if err = cmd.Start(); err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}
	e.socket = socket
	e.wg.Go(func() {
		_ = cmd.Wait()
		e.mu.Lock()
		defer e.mu.Unlock()
		e.socket = ""
		_ = os.RemoveAll(dir)
	})
	return socket, nil
}

func (e *editor) dial(ctx context.Context) (net.Conn, error) {
	socket, err := e.start()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	for {
		var d net.Dialer
		if c, err := d.DialContext(ctx, "unix", socket); err == nil {
			return c, nil
		}
		e.mu.Lock()
		running := e.socket == socket
		e.mu.Unlock()
		if !running {
			return nil, errors.New("code-server exited before startup")
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}
