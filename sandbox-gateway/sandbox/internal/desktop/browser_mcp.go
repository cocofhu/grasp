package desktop

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"
	"sync"
	"time"
)

// browserFrontIDPrefix marks select_page requests the proxy injects; their
// responses never reach the agent.
const browserFrontIDPrefix = "grasp-front-"

// noFront means the proxy does not know which page is in front.
const noFront = -1

// BrowserProxy relays a stdio browser MCP (chrome-devtools-mcp) and keeps the
// page the agent works on in front. chrome-devtools-mcp routes page tools by
// pageId and select_page only focuses with bringToFront, so without this the
// agent can drive a background tab while the user watches another one.
type BrowserProxy struct {
	Chat string
	// Control, when set, suppresses tab switching while the user holds the
	// desktop.
	Control *ControlStore
	// FrontTimeout bounds one injected select_page (default 5s).
	FrontTimeout time.Duration

	mu        sync.Mutex
	waiters   map[string]chan bool
	seq       int
	front     int
	inputID   string
	inputDone func()
	stopped   bool
}

// Serve relays agent requests from in to child and child output to out until
// either side ends.
func (p *BrowserProxy) Serve(ctx context.Context, in io.Reader, out io.Writer, child io.Writer, childOut io.Reader) error {
	p.mu.Lock()
	p.waiters = map[string]chan bool{}
	p.front = noFront
	p.stopped = false
	p.mu.Unlock()
	defer p.finishInput(nil)
	out = &browserReplies{dst: out}
	down := make(chan error, 1)
	go func() { down <- p.relayDown(childOut, out) }()
	up := make(chan error, 1)
	go func() { up <- p.relayUp(ctx, in, child, out) }()
	select {
	case err := <-down:
		return err
	case err := <-up:
		if c, ok := child.(io.Closer); ok {
			_ = c.Close()
		}
		if err != nil {
			return err
		}
		return <-down
	}
}

func (p *BrowserProxy) relayUp(ctx context.Context, in io.Reader, child, out io.Writer) error {
	r := bufio.NewReader(in)
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 {
			if werr := p.forward(ctx, line, child, out); werr != nil {
				return werr
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func (p *BrowserProxy) relayDown(childOut io.Reader, out io.Writer) error {
	r := bufio.NewReader(childOut)
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 && !p.claim(line) {
			p.finishInput(line)
			if _, werr := out.Write(line); werr != nil {
				return werr
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// claim swallows the response to an injected request and hands it to its
// waiter. Late responses after a timeout are dropped too.
func (p *BrowserProxy) claim(line []byte) bool {
	if !bytes.Contains(line, []byte(browserFrontIDPrefix)) {
		return false
	}
	var msg struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Error  json.RawMessage `json:"error"`
		Result struct {
			IsError bool `json:"isError"`
		} `json:"result"`
	}
	if json.Unmarshal(line, &msg) != nil || msg.Method != "" {
		return false
	}
	var id string
	if json.Unmarshal(msg.ID, &id) != nil || !strings.HasPrefix(id, browserFrontIDPrefix) {
		return false
	}
	p.mu.Lock()
	ch := p.waiters[id]
	delete(p.waiters, id)
	p.mu.Unlock()
	if ch != nil {
		ch <- (len(msg.Error) == 0 || string(msg.Error) == "null") && !msg.Result.IsError
	}
	return true
}

// toolCall is a decoded tools/call request. Unknown fields stay in the raw
// maps so a rewritten request keeps them.
type toolCall struct {
	msg, params map[string]json.RawMessage
	name        string
	args        map[string]json.RawMessage
}

func parseToolCall(line []byte) (*toolCall, bool) {
	var c toolCall
	var method string
	if json.Unmarshal(line, &c.msg) != nil || json.Unmarshal(c.msg["method"], &method) != nil || method != "tools/call" {
		return nil, false
	}
	if json.Unmarshal(c.msg["params"], &c.params) != nil || json.Unmarshal(c.params["name"], &c.name) != nil {
		return nil, false
	}
	if raw, ok := c.params["arguments"]; ok && json.Unmarshal(raw, &c.args) != nil {
		return nil, false
	}
	if c.args == nil {
		c.args = map[string]json.RawMessage{}
	}
	return &c, true
}

func (c *toolCall) encode() ([]byte, error) {
	args, err := json.Marshal(c.args)
	if err != nil {
		return nil, err
	}
	c.params["arguments"] = args
	params, err := json.Marshal(c.params)
	if err != nil {
		return nil, err
	}
	c.msg["params"] = params
	b, err := json.Marshal(c.msg)
	return append(b, '\n'), err
}

// forward writes one agent line to the child, first bringing the target page
// to front when the agent moves to another page.
func (p *BrowserProxy) forward(ctx context.Context, line []byte, child, out io.Writer) error {
	call, ok := parseToolCall(line)
	if !ok {
		_, err := child.Write(line)
		return err
	}
	// Even a nominal read can bring the target page to the front. Reserve
	// the desktop before any injected select_page or original tool call.
	if p.Chat != "" && p.Control != nil {
		id := call.msg["id"]
		if len(id) == 0 {
			return nil
		}
		release, err := p.Control.beginInput(p.Chat)
		if err != nil {
			p.setFront(noFront)
			return json.NewEncoder(out).Encode(rpcResponse{JSONRPC: "2.0", ID: id, Result: errResult(err.Error())})
		}
		p.mu.Lock()
		if p.stopped {
			p.mu.Unlock()
			release()
			return context.Canceled
		}
		p.inputID, p.inputDone = string(id), release
		p.mu.Unlock()
	}
	userHolds := p.Control != nil && p.Control.Read().Holder == HolderUser
	args := call.args
	pageID, hasPage := intArg(args, "pageId")
	switch call.name {
	case "select_page":
		if _, set := args["bringToFront"]; !set && !userHolds && hasPage {
			args["bringToFront"] = json.RawMessage("true")
			if b, err := call.encode(); err == nil {
				line = b
			}
		}
		front := noFront
		if raw, ok := args["bringToFront"]; ok && string(raw) == "true" && hasPage {
			front = pageID
		}
		p.setFront(front)
	case "new_page", "close_page":
		p.setFront(noFront)
	default:
		if userHolds {
			p.setFront(noFront)
		} else if hasPage && p.frontPage() != pageID {
			if err := p.bringToFront(ctx, pageID, child); err != nil {
				return err
			}
		}
	}
	_, err := child.Write(line)
	return err
}

// bringToFront asks the child to focus pageID and waits for its answer, so the
// agent's call runs on the page the user now sees.
func (p *BrowserProxy) bringToFront(ctx context.Context, pageID int, child io.Writer) error {
	p.mu.Lock()
	p.seq++
	id := browserFrontIDPrefix + strconv.Itoa(p.seq)
	ch := make(chan bool, 1)
	p.waiters[id] = ch
	p.mu.Unlock()
	req, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": id, "method": "tools/call",
		"params": map[string]any{"name": "select_page", "arguments": map[string]any{"pageId": pageID, "bringToFront": true}},
	})
	if _, err := child.Write(append(req, '\n')); err != nil {
		return err
	}
	timeout := p.FrontTimeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case ok := <-ch:
		if ok {
			p.setFront(pageID)
		}
	case <-timer.C:
		p.mu.Lock()
		delete(p.waiters, id)
		p.mu.Unlock()
	case <-ctx.Done():
		return ctx.Err()
	}
	return nil
}

func (p *BrowserProxy) setFront(id int) {
	p.mu.Lock()
	p.front = id
	p.mu.Unlock()
}

func (p *BrowserProxy) frontPage() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.front
}

func intArg(args map[string]json.RawMessage, key string) (int, bool) {
	raw, ok := args[key]
	if !ok {
		return 0, false
	}
	var n int
	if json.Unmarshal(raw, &n) != nil {
		return 0, false
	}
	return n, true
}

// Child replies and locally refused tool calls share the agent's stdout.
type browserReplies struct {
	mu  sync.Mutex
	dst io.Writer
}

func (r *browserReplies) Write(b []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.dst.Write(b)
}

// An MCP response ends the critical section. Notifications and replies to
// injected calls cannot end it. A closed proxy must release any pending call.
func (p *BrowserProxy) finishInput(line []byte) {
	if p.Chat == "" {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if line == nil {
		p.stopped = true
	}
	if p.inputDone == nil {
		return
	}
	if line != nil {
		var reply struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		if json.Unmarshal(line, &reply) != nil || reply.Method != "" || string(reply.ID) != p.inputID {
			return
		}
	}
	p.inputDone()
	p.inputID, p.inputDone = "", nil
}
