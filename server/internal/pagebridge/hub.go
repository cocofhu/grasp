// Package pagebridge relays page-operation commands from an agent's MCP tool
// call to the direct-preview drawer a user opened, and carries results back.
//
// A drawer connection registers under (run, node, owner). The owner is the
// person the drawer belongs to; a command is routed only to the owner of the
// turn that issued it, so an agent never acts on someone else's page.
package pagebridge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cocofhu/grasp/internal/prompts"
)

type Status string

const (
	StatusOnline  Status = "online"
	StatusPaused  Status = "paused"
	StatusOffline Status = "offline"
)

const (
	DefaultPauseWait      = 15 * time.Second
	DefaultReconnectWait  = 10 * time.Second
	DefaultCommandTimeout = 30 * time.Second
	// DefaultCallBudget bounds one tool call end to end (pause wait, command,
	// reconnect and the follow-up state read) below the MCP client timeout.
	DefaultCallBudget = 50 * time.Second
)

var (
	ErrBadSession = prompts.NewError(prompts.PageBridgeBadSession, nil)
	ErrOffline    = prompts.NewError(prompts.PageBridgeOffline, nil)
	ErrPaused     = prompts.NewError(prompts.PageBridgePaused, nil)
	ErrTimeout    = prompts.NewError(prompts.PageBridgeTimeout, nil)
	ErrStopped    = prompts.NewError(prompts.PageBridgeStopped, nil)
	ErrCancelled  = prompts.NewError(prompts.PageBridgeCancelled, nil)
	ErrLost       = prompts.NewError(prompts.PageBridgeLost, nil)
	ErrPinnedGone = prompts.NewError(prompts.PageBridgePinnedGone, nil)
	errLost       = errors.New("controller lost")
)

// Key identifies whose page, on which run and node.
type Key struct {
	RunID  string
	NodeID string
	Owner  string
}

// Command is one page operation. Action is state|click|input|select|scroll.
type Command struct {
	Action string         `json:"action"`
	Args   map[string]any `json:"args,omitempty"`
}

// Result is what the page reported for a command.
type Result struct {
	OK bool `json:"ok"`
	// Code names the page executor's own outcome, worded for the Agent by
	// the server; Params fill it. Error and Note pass through what the page
	// controller said, and are all that older executors send.
	Code   string         `json:"code,omitempty"`
	Params map[string]any `json:"params,omitempty"`
	Error  string         `json:"error,omitempty"`
	Note   string         `json:"note,omitempty"`
	State  map[string]any `json:"state,omitempty"`
	// Unconfirmed means the page went away mid-command; State, when present,
	// is the page as it looked after it came back.
	Unconfirmed bool `json:"-"`
}

type outcome struct {
	res Result
	err error
}

type watchKey struct{ runID, owner string }

type watcher struct {
	send func([]byte) error
	last map[string]Status
}

// Hub tracks drawer connections and in-flight commands. The zero value is not
// usable; call NewHub.
type Hub struct {
	PauseWait      time.Duration
	ReconnectWait  time.Duration
	CommandTimeout time.Duration
	CallBudget     time.Duration

	mu       sync.Mutex
	conns    map[Key]map[*Conn]struct{}
	lost     map[Key]time.Time
	watchers map[watchKey]map[*watcher]struct{}
	pins     map[string]*pin
	wake     chan struct{}
	seq      uint64
	now      func() time.Time
}

func NewHub() *Hub {
	return &Hub{
		PauseWait:      DefaultPauseWait,
		ReconnectWait:  DefaultReconnectWait,
		CommandTimeout: DefaultCommandTimeout,
		CallBudget:     DefaultCallBudget,
		conns:          map[Key]map[*Conn]struct{}{},
		lost:           map[Key]time.Time{},
		watchers:       map[watchKey]map[*watcher]struct{}{},
		pins:           map[string]*pin{},
		wake:           make(chan struct{}),
		now:            time.Now,
	}
}

// Conn is one drawer connection. send must be safe for concurrent use.
type Conn struct {
	hub      *Hub
	key      Key
	send     func([]byte) error
	tab      string
	on       bool
	visible  bool
	activeAt uint64
	closed   bool
	pending  map[string]chan outcome
	lostCh   chan struct{}
	sent     string
}

// Attach registers a drawer connection. It stays offline until SetControl.
func (h *Hub) Attach(key Key, send func([]byte) error) *Conn {
	c := &Conn{hub: h, key: key, send: send, pending: map[string]chan outcome{}, lostCh: make(chan struct{})}
	h.mu.Lock()
	if h.conns[key] == nil {
		h.conns[key] = map[*Conn]struct{}{}
	}
	h.conns[key][c] = struct{}{}
	h.mu.Unlock()
	return c
}

// pin binds one turn's page session to the browser tab its first command went
// to. A reload of that tab reconnects with the same tab id and still matches.
type pin struct {
	key  Key
	tab  string
	conn *Conn
	seq  uint64
}

func (p *pin) matches(c *Conn) bool {
	if p.tab != "" {
		return c.tab == p.tab
	}
	return c == p.conn
}

// SetTab records the preview page's per-tab id; call it before SetControl.
func (c *Conn) SetTab(tab string) {
	c.hub.mu.Lock()
	c.tab = tab
	c.hub.mu.Unlock()
}

// SetControl records the drawer's toggle and tab visibility. The connection
// that most recently became on and visible is the one commands go to, unless
// the turn is already pinned to another tab (see DoSession).
func (c *Conn) SetControl(on, visible bool) {
	h := c.hub
	h.mu.Lock()
	if c.closed {
		h.mu.Unlock()
		return
	}
	wasEligible := c.on && c.visible
	c.on, c.visible = on, visible
	if on && visible && !wasEligible {
		h.seq++
		c.activeAt = h.seq
	}
	var stopped []chan outcome
	if !on {
		for id, ch := range c.pending {
			stopped = append(stopped, ch)
			delete(c.pending, id)
		}
	}
	sends := h.changedLocked(c.key)
	h.mu.Unlock()
	for _, ch := range stopped {
		ch <- outcome{err: ErrStopped}
	}
	deliver(sends)
}

// Deliver hands a page_result frame to the waiting command, if any.
func (c *Conn) Deliver(id string, res Result) {
	h := c.hub
	h.mu.Lock()
	ch := c.pending[id]
	delete(c.pending, id)
	h.mu.Unlock()
	if ch != nil {
		ch <- outcome{res: res}
	}
}

// Detach drops the connection. Commands in flight wait for a reconnect.
func (c *Conn) Detach() {
	h := c.hub
	h.mu.Lock()
	if c.closed {
		h.mu.Unlock()
		return
	}
	c.closed = true
	close(c.lostCh)
	c.pending = map[string]chan outcome{}
	if c.on {
		h.lost[c.key] = h.now()
	}
	if set := h.conns[c.key]; set != nil {
		delete(set, c)
		if len(set) == 0 {
			delete(h.conns, c.key)
		}
	}
	for k, t := range h.lost {
		if h.now().Sub(t) > h.ReconnectWait {
			delete(h.lost, k)
		}
	}
	sends := h.changedLocked(c.key)
	h.mu.Unlock()
	deliver(sends)
}

// Watch streams status changes for every node of a run owned by owner (the
// logged-in workbench, where the same person may be chatting). It returns a
// func that stops watching.
func (h *Hub) Watch(runID, owner string, send func([]byte) error) func() {
	wk := watchKey{runID, owner}
	w := &watcher{send: send, last: map[string]Status{}}
	h.mu.Lock()
	if h.watchers[wk] == nil {
		h.watchers[wk] = map[*watcher]struct{}{}
	}
	h.watchers[wk][w] = struct{}{}
	var sends []pendingSend
	for key := range h.conns {
		if key.RunID != runID || key.Owner != owner {
			continue
		}
		st, _ := h.statusLocked(key)
		if st != StatusOffline {
			w.last[key.NodeID] = st
			sends = append(sends, pendingSend{send, stateFrame(key.NodeID, st, nil)})
		}
	}
	h.mu.Unlock()
	deliver(sends)
	return func() {
		h.mu.Lock()
		if set := h.watchers[wk]; set != nil {
			delete(set, w)
			if len(set) == 0 {
				delete(h.watchers, wk)
			}
		}
		h.mu.Unlock()
	}
}

// Status reports the owner's page state for a run node.
func (h *Hub) Status(key Key) Status {
	h.mu.Lock()
	defer h.mu.Unlock()
	st, _ := h.statusLocked(key)
	return st
}

// Do runs one command on the owner's page. When the page is paused it waits
// up to PauseWait; when the page drops mid-command it waits up to
// ReconnectWait and returns the fresh state marked Unconfirmed. Commands are
// never replayed.
func (h *Hub) Do(ctx context.Context, key Key, cmd Command) (Result, error) {
	return h.DoSession(ctx, key, "", nil, cmd)
}

// DoSession is Do for one turn's page session. The first command pins the
// session to the tab it went to; later commands of the session only go to that
// tab (or its reload), never to another tab that came to the front. The pin is
// dropped when done closes. Without a session or done it behaves like Do.
func (h *Hub) DoSession(ctx context.Context, key Key, session string, done <-chan struct{}, cmd Command) (Result, error) {
	if done == nil {
		session = ""
	}
	ctx, cancel := context.WithTimeout(ctx, h.CallBudget)
	defer cancel()
	c, err := h.waitActive(ctx, key, session, done)
	if err != nil {
		return Result{}, err
	}
	res, err := h.run(ctx, c, cmd)
	if !errors.Is(err, errLost) {
		return res, err
	}
	c2, err := h.waitActive(ctx, key, session, done)
	if err != nil {
		return Result{Unconfirmed: true}, ErrLost
	}
	st, err := h.run(ctx, c2, Command{Action: "state"})
	if err != nil {
		return Result{Unconfirmed: true}, ErrLost
	}
	st.Unconfirmed = true
	return st, nil
}

func (h *Hub) waitActive(ctx context.Context, key Key, session string, done <-chan struct{}) (*Conn, error) {
	var pausedUntil time.Time
	for {
		h.mu.Lock()
		var p *pin
		if session != "" {
			p = h.pins[session]
		}
		st, active := h.statusForLocked(key, p)
		if active != nil {
			var sends []pendingSend
			if session != "" && p == nil {
				sends = h.pinLocked(session, key, active, done)
			}
			h.mu.Unlock()
			deliver(sends)
			return active, nil
		}
		now := h.now()
		var until time.Time
		fail := ErrOffline
		if p != nil {
			fail = ErrPinnedGone
		}
		if st == StatusPaused {
			if pausedUntil.IsZero() {
				pausedUntil = now.Add(h.PauseWait)
			}
			until, fail = pausedUntil, ErrPaused
		} else if t, ok := h.lost[key]; ok {
			until = t.Add(h.ReconnectWait)
		}
		wake := h.wake
		h.mu.Unlock()
		d := until.Sub(now)
		if d <= 0 {
			return nil, fail
		}
		timer := time.NewTimer(d)
		select {
		case <-wake:
			timer.Stop()
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return nil, ctxErr(ctx, fail)
		}
	}
}

func (h *Hub) run(ctx context.Context, c *Conn, cmd Command) (Result, error) {
	h.mu.Lock()
	if c.closed {
		h.mu.Unlock()
		return Result{}, errLost
	}
	h.seq++
	id := "c" + strconv.FormatUint(h.seq, 10)
	ch := make(chan outcome, 1)
	c.pending[id] = ch
	lostCh := c.lostCh
	h.mu.Unlock()

	frame, _ := json.Marshal(map[string]any{"type": "page_cmd", "id": id, "action": cmd.Action, "args": cmd.Args})
	if err := c.send(frame); err != nil {
		h.drop(c, id)
		return Result{}, errLost
	}
	timer := time.NewTimer(h.CommandTimeout)
	defer timer.Stop()
	select {
	case o := <-ch:
		return o.res, o.err
	case <-lostCh:
		return Result{}, errLost
	case <-timer.C:
		h.abandon(c, id)
		return Result{}, ErrTimeout
	case <-ctx.Done():
		h.abandon(c, id)
		return Result{}, ctxErr(ctx, ErrTimeout)
	}
}

func ctxErr(ctx context.Context, onDeadline error) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return onDeadline
	}
	return ErrCancelled
}

func (h *Hub) drop(c *Conn, id string) {
	h.mu.Lock()
	delete(c.pending, id)
	h.mu.Unlock()
}

// abandon forgets a command and tells the page to stop it.
func (h *Hub) abandon(c *Conn, id string) {
	h.drop(c, id)
	frame, _ := json.Marshal(map[string]any{"type": "page_cmd_cancel", "id": id})
	_ = c.send(frame)
}

// pinLocked pins session to c's tab until done closes, and returns the state
// frames telling drawers which one is now active.
func (h *Hub) pinLocked(session string, key Key, c *Conn, done <-chan struct{}) []pendingSend {
	h.seq++
	h.pins[session] = &pin{key: key, tab: c.tab, conn: c, seq: h.seq}
	go func() {
		<-done
		h.mu.Lock()
		delete(h.pins, session)
		sends := h.changedLocked(key)
		h.mu.Unlock()
		deliver(sends)
	}()
	return h.changedLocked(key)
}

// pinForLocked is the newest pin on key, or nil.
func (h *Hub) pinForLocked(key Key) *pin {
	var latest *pin
	for _, p := range h.pins {
		if p.key == key && (latest == nil || p.seq > latest.seq) {
			latest = p
		}
	}
	return latest
}

func (h *Hub) statusLocked(key Key) (Status, *Conn) {
	return h.statusForLocked(key, h.pinForLocked(key))
}

// statusForLocked picks the active connection among those p allows (all of
// them when p is nil).
func (h *Hub) statusForLocked(key Key, p *pin) (Status, *Conn) {
	var active *Conn
	anyOn := false
	for c := range h.conns[key] {
		if c.closed || !c.on || (p != nil && !p.matches(c)) {
			continue
		}
		anyOn = true
		if c.visible && (active == nil || c.activeAt > active.activeAt) {
			active = c
		}
	}
	switch {
	case active != nil:
		return StatusOnline, active
	case anyOn:
		return StatusPaused, nil
	default:
		return StatusOffline, nil
	}
}

type pendingSend struct {
	send  func([]byte) error
	frame []byte
}

func deliver(sends []pendingSend) {
	for _, s := range sends {
		_ = s.send(s.frame)
	}
}

// stateFrame builds a page_control_state frame. Drawers get active and no
// node id (public frames never carry ids); watchers get the node id.
func stateFrame(nodeID string, st Status, active *bool) []byte {
	m := map[string]any{"type": "page_control_state", "state": st}
	if nodeID != "" {
		m["nodeId"] = nodeID
	}
	if active != nil {
		m["active"] = *active
	}
	b, _ := json.Marshal(m)
	return b
}

// changedLocked wakes waiters and returns the state frames to send: each
// drawer learns whether it is the active one, watchers learn the status.
func (h *Hub) changedLocked(key Key) []pendingSend {
	close(h.wake)
	h.wake = make(chan struct{})
	st, active := h.statusLocked(key)
	var out []pendingSend
	for c := range h.conns[key] {
		isActive := c == active
		sig := string(st) + "|" + strconv.FormatBool(isActive)
		if c.sent == sig {
			continue
		}
		c.sent = sig
		out = append(out, pendingSend{c.send, stateFrame("", st, &isActive)})
	}
	for w := range h.watchers[watchKey{key.RunID, key.Owner}] {
		prev, seen := w.last[key.NodeID]
		if !seen {
			prev = StatusOffline
		}
		if prev == st {
			continue
		}
		w.last[key.NodeID] = st
		out = append(out, pendingSend{w.send, stateFrame(key.NodeID, st, nil)})
	}
	return out
}

// UserOwner is the owner id of a logged-in user.
func UserOwner(username string) string {
	username = strings.TrimSpace(username)
	if username == "" {
		return ""
	}
	return "user:" + username
}

// TokenOwner is the owner id of an anonymous credential (share link or
// drawer session): stable for the credential, without revealing it.
func TokenOwner(kind, token string) string {
	token = strings.TrimSpace(token)
	if token == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(token))
	return kind + ":" + hex.EncodeToString(sum[:8])
}

// TurnSource resolves a page session id to who started the turn it belongs
// to, and a channel closed when that turn ends or is cancelled.
type TurnSource interface {
	PageTurn(runID, nodeID, sessionID string) (owner string, done <-chan struct{}, ok bool)
}

// Router resolves the turn owner and runs the command on their page.
type Router struct {
	Hub   *Hub
	Turns TurnSource
}

func (r *Router) Do(runID, nodeID, sessionID string, cmd Command) (Result, error) {
	if r == nil || r.Hub == nil || r.Turns == nil {
		return Result{}, ErrOffline
	}
	owner, done, ok := r.Turns.PageTurn(runID, nodeID, sessionID)
	if !ok || owner == "" {
		return Result{}, ErrBadSession
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if done != nil {
		go func() {
			select {
			case <-done:
				cancel()
			case <-ctx.Done():
			}
		}()
	}
	return r.Hub.DoSession(ctx, Key{RunID: runID, NodeID: nodeID, Owner: owner}, sessionID, done, cmd)
}
