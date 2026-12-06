package acp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"backend/internal/provider"
)

// Conn is a bidirectional JSON-RPC connection over NDJSON on a subprocess stdio pair.
type Conn struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout *bufio.Scanner

	writeMu sync.Mutex
	nextID  atomic.Int64

	// 禁止同连接上并发 session/prompt（与宿主侧 FIFO 队列双保险，避免 JSON-RPC 交错）
	sessionPromptCallMu sync.Mutex

	pendingMu sync.Mutex
	pending   map[int64]chan json.RawMessage
	closed    bool // guarded by pendingMu, together with readErr

	// 当前进行中的 session/prompt 的 JSON-RPC id（用于 Stop → $/cancel_request）
	promptMu       sync.Mutex
	activePromptID int64

	onNotification func(raw json.RawMessage) error
	onRequest      func(ctx context.Context, method string, id json.RawMessage, raw json.RawMessage) error

	readErr  error
	done     chan struct{}
	once     sync.Once
	waitOnce sync.Once
	waitErr  error
	closeErr error

	logMu  sync.RWMutex
	logSID string // sessionId 或握手阶段的 handshake，日志统一 sid= 前缀
}

// pumpAgentStderr keeps CLI diagnostics in the log and terminal after
// redacting the exact credentials passed to that particular child process.
func pumpAgentStderr(r *os.File, pid int, env []string) {
	defer func() {
		if err := r.Close(); err != nil {
			log.Printf("agent pid=%d stderr close: %v", pid, err)
		}
	}()
	s := bufio.NewScanner(r)
	buf := make([]byte, 0, 64*1024)
	s.Buffer(buf, 1024*1024)
	privateKey := false
	for s.Scan() {
		line := s.Text()
		if strings.Contains(line, "-----BEGIN ") && strings.Contains(line, "PRIVATE KEY-----") {
			privateKey = true
		}
		if privateKey {
			privateKey = !strings.Contains(line, "-----END ") || !strings.Contains(line, "PRIVATE KEY-----")
			line = "[redacted]"
		} else {
			line = provider.RedactDiagnostic(line, env)
		}
		log.Printf("agent pid=%d stderr | %s", pid, line)
		_, _ = fmt.Fprintln(os.Stderr, line)
	}
	if err := s.Err(); err != nil {
		log.Printf("agent pid=%d stderr reader: %v", pid, err)
	}
}

// StartAgent wires the provider's executable and arguments to ACP over stdio.
func StartAgent(ctx context.Context, bin string, args, env []string) (*Conn, error) {
	if bin == "" {
		return nil, errors.New("empty agent executable")
	}
	c := exec.CommandContext(ctx, bin, args...)
	c.Env = env
	stdin, err := c.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := c.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, err
	}
	stderrR, stderrW, err := os.Pipe()
	if err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, err
	}
	c.Stderr = stderrW
	if err := c.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		_ = stderrW.Close()
		_ = stderrR.Close()
		return nil, err
	}
	// 子进程已 dup stderr；关闭父进程持有的写端，避免管道永不 EOF，并保证子进程退出后读端能结束。
	_ = stderrW.Close()
	pid := 0
	if c.Process != nil {
		pid = c.Process.Pid
	}
	go pumpAgentStderr(stderrR, pid, env)
	conn := &Conn{
		cmd:     c,
		stdin:   stdin,
		stdout:  bufio.NewScanner(stdout),
		pending: make(map[int64]chan json.RawMessage),
		done:    make(chan struct{}),
	}
	conn.stdout.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	conn.SetLogSID("handshake")
	go conn.readLoop()
	return conn, nil
}

// SetLogSID 设置日志中的 sid= 片段（握手阶段为 handshake，session/new 后为真实 sessionId）。
func (c *Conn) SetLogSID(s string) {
	c.logMu.Lock()
	c.logSID = s
	c.logMu.Unlock()
}

func (c *Conn) logTag() string {
	c.logMu.RLock()
	s := c.logSID
	c.logMu.RUnlock()
	if s == "" {
		return "sid=pending"
	}
	return "sid=" + s
}

func (c *Conn) SetNotificationHandler(fn func(raw json.RawMessage) error) {
	c.onNotification = fn
}

func (c *Conn) SetRequestHandler(fn func(ctx context.Context, method string, id json.RawMessage, raw json.RawMessage) error) {
	c.onRequest = fn
}

func (c *Conn) readLoop() {
	var readErr error
	defer func() { _ = c.shutdown(readErr) }()
	for c.stdout.Scan() {
		// Responses and requests outlive this iteration in other goroutines;
		// Scanner reuses its buffer on the next Scan.
		line := bytes.Clone(c.stdout.Bytes())
		in, err := classifyInbound(line)
		if err != nil {
			readErr = err
			log.Printf("acp %s: parsing a stdout line failed (ending the read loop): %v", c.logTag(), err)
			return
		}
		switch in.Kind {
		case InboundResponse:
			var env struct {
				ID json.RawMessage `json:"id"`
			}
			if err := json.Unmarshal(in.Raw, &env); err != nil {
				log.Printf("acp %s: parsing a response ID failed (skipped): %v", c.logTag(), err)
				continue
			}
			if key := JSONRPCIDKey(env.ID); key != "" {
				if n, err := strconv.ParseInt(key, 10, 64); err == nil {
					ch := c.takePending(n)
					if ch != nil {
						ch <- in.Raw
						close(ch)
					}
				}
			}
		case InboundNotification:
			if c.onNotification != nil {
				if err := c.onNotification(in.Raw); err != nil {
					log.Printf("acp %s: handling a notification failed method=%q: %v", c.logTag(), in.Method, err)
				}
			}
		case InboundRequest:
			if c.onRequest != nil {
				// Handle in background so read loop keeps draining (permissions, etc.).
				go func(in Inbound) {
					ctx := context.Background()
					if err := c.onRequest(ctx, in.Method, in.RawID, in.Raw); err != nil {
						log.Printf("acp %s: handling a request failed method=%q: %v", c.logTag(), in.Method, err)
					}
				}(in)
			}
		default:
			preview := string(line)
			const maxPreviewLen = 200
			if len(preview) > maxPreviewLen {
				preview = preview[:maxPreviewLen] + "…"
			}
			log.Printf("acp %s: ignoring an unclassifiable JSON-RPC line: %s", c.logTag(), preview)
		}
	}
	if err := c.stdout.Err(); err != nil {
		readErr = err
		log.Printf("acp %s: stdout read error: %v", c.logTag(), err)
	}
}

// Wait waits for the subprocess to exit after the connection is closed.
func (c *Conn) Wait() error {
	c.waitOnce.Do(func() {
		if c.cmd != nil {
			c.waitErr = c.cmd.Wait()
		}
	})
	return c.waitErr
}

func (c *Conn) Done() <-chan struct{} { return c.done }

func (c *Conn) ReadErr() error {
	c.pendingMu.Lock()
	defer c.pendingMu.Unlock()
	return c.readErr
}

// Process returns the Agent subprocess handle, if started.
func (c *Conn) Process() *os.Process {
	if c.cmd == nil {
		return nil
	}
	return c.cmd.Process
}

func (c *Conn) Close() error {
	return c.shutdown(nil)
}

// shutdown invalidates the connection and pending calls atomically. A fatal
// reader error is a transport failure even if the Agent is still alive: stop
// that process before its owner waits for it, and unblock any stdin writer.
func (c *Conn) shutdown(readErr error) error {
	c.once.Do(func() {
		c.pendingMu.Lock()
		c.closed = true
		c.readErr = readErr
		close(c.done)
		for _, ch := range c.pending {
			close(ch)
		}
		c.pending = nil
		c.pendingMu.Unlock()
		if c.cmd != nil && c.cmd.Process != nil {
			_ = c.cmd.Process.Kill()
		}
		if c.stdin != nil {
			c.closeErr = c.stdin.Close()
		}
	})
	return c.closeErr
}

func (c *Conn) connectionError() error {
	c.pendingMu.Lock()
	defer c.pendingMu.Unlock()
	if c.readErr != nil {
		return fmt.Errorf("connection closed: %w", c.readErr)
	}
	return errors.New("connection closed")
}

func (c *Conn) takePending(id int64) chan json.RawMessage {
	c.pendingMu.Lock()
	defer c.pendingMu.Unlock()
	ch, ok := c.pending[id]
	if ok {
		delete(c.pending, id)
	}
	return ch
}

// Call sends a JSON-RPC request and waits for the matching response object (full line).
func (c *Conn) Call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	id := c.nextID.Add(1)
	trackPrompt := method == "session/prompt"
	if trackPrompt {
		c.sessionPromptCallMu.Lock()
		defer c.sessionPromptCallMu.Unlock()
		c.promptMu.Lock()
		c.activePromptID = id
		c.promptMu.Unlock()
		defer func() {
			c.promptMu.Lock()
			if c.activePromptID == id {
				c.activePromptID = 0
			}
			c.promptMu.Unlock()
		}()
	}
	req := map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  method,
		"params":  params,
	}
	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	ch := make(chan json.RawMessage, 1)
	c.pendingMu.Lock()
	if c.closed {
		c.pendingMu.Unlock()
		return nil, c.connectionError()
	}
	c.pending[id] = ch
	c.pendingMu.Unlock()

	if err := c.writeLine(body); err != nil {
		c.takePending(id)
		log.Printf("acp %s: Call write failed method=%q id=%d: %v", c.logTag(), method, id, err)
		return nil, err
	}
	select {
	case <-ctx.Done():
		c.takePending(id)
		log.Printf("acp %s: Call cancelled method=%q id=%d: %v", c.logTag(), method, id, ctx.Err())
		return nil, ctx.Err()
	case raw, ok := <-ch:
		if !ok {
			log.Printf("acp %s: Call connection closed method=%q id=%d", c.logTag(), method, id)
			return nil, c.connectionError()
		}
		var env struct {
			Result json.RawMessage `json:"result"`
			Error  *RPCError       `json:"error"`
		}
		if err := json.Unmarshal(raw, &env); err != nil {
			log.Printf("acp %s: Call response JSON invalid method=%q id=%d: %v", c.logTag(), method, id, err)
			return nil, err
		}
		if env.Error != nil {
			log.Printf("acp %s: Call RPC error method=%q id=%d code=%d msg=%q", c.logTag(), method, id, env.Error.Code, env.Error.Message)
			return nil, env.Error
		}
		return env.Result, nil
	}
}

// Notify sends a JSON-RPC notification (no response).
func (c *Conn) Notify(method string, params any) error {
	req := map[string]any{
		"jsonrpc": "2.0",
		"method":  method,
		"params":  params,
	}
	body, err := json.Marshal(req)
	if err != nil {
		return err
	}
	if err := c.writeLine(body); err != nil {
		log.Printf("acp %s: Notify write failed method=%q: %v", c.logTag(), method, err)
		return err
	}
	return nil
}

// CancelSessionTurn 通知 Agent 停止当前轮次：先 session/cancel，再对进行中的 session/prompt 发 $/cancel_request（ACP 草案）。
func (c *Conn) CancelSessionTurn(sessionID string) error {
	if err := c.Notify("session/cancel", map[string]any{"sessionId": sessionID}); err != nil {
		return err
	}
	c.promptMu.Lock()
	pid := c.activePromptID
	c.promptMu.Unlock()
	if pid == 0 {
		return nil
	}
	if err := c.Notify("$/cancel_request", map[string]any{"id": pid}); err != nil {
		log.Printf("acp %s: $/cancel_request failed id=%d (session/cancel was sent): %v", c.logTag(), pid, err)
	} else {
		log.Printf("acp %s: sent $/cancel_request id=%d", c.logTag(), pid)
	}
	return nil
}

func (c *Conn) RespondRaw(id json.RawMessage, result any) error {
	var idVal any
	if len(id) == 0 || string(id) == "null" {
		return errors.New("missing rpc id")
	}
	if err := json.Unmarshal(id, &idVal); err != nil {
		return err
	}
	resp := map[string]any{"jsonrpc": "2.0", "id": idVal, "result": result}
	body, err := json.Marshal(resp)
	if err != nil {
		return err
	}
	return c.writeLine(body)
}

func (c *Conn) RespondError(id json.RawMessage, code int, message string) error {
	var idVal any
	if len(id) == 0 || string(id) == "null" {
		return errors.New("missing rpc id")
	}
	if err := json.Unmarshal(id, &idVal); err != nil {
		return err
	}
	resp := map[string]any{
		"jsonrpc": "2.0",
		"id":      idVal,
		"error":   map[string]any{"code": code, "message": message},
	}
	body, err := json.Marshal(resp)
	if err != nil {
		return err
	}
	return c.writeLine(body)
}

func (c *Conn) writeLine(b []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	select {
	case <-c.done:
		return c.connectionError()
	default:
	}
	_, err := c.stdin.Write(append(b, '\n'))
	if err != nil {
		log.Printf("acp %s: stdin write failed: %v", c.logTag(), err)
		return fmt.Errorf("agent stdin: %w", err)
	}
	return nil
}

// PID is the agent subprocess's pid (0 when it never started).
func (c *Conn) PID() int {
	if c == nil || c.cmd == nil || c.cmd.Process == nil {
		return 0
	}
	return c.cmd.Process.Pid
}
