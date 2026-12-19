package handler

import (
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xfixes"
	"github.com/jezek/xgb/xproto"
)

const clipboardChangeWait = 180 * time.Millisecond

type clipboardState struct {
	Generation string `json:"generation"`
	Revision   uint64 `json:"revision"`
	Owned      bool   `json:"owned"`
}

func (s clipboardState) token() string {
	return s.Generation + ":" + strconv.FormatUint(s.Revision, 10)
}

// State reports X11 CLIPBOARD ownership changes without reading selection data.
func (m *ClipboardMonitor) State(c *gin.Context) {
	state, err := m.snapshot(c.Request.Context(), c.Query("after"))
	if err != nil {
		c.Status(http.StatusServiceUnavailable)
		return
	}
	c.JSON(http.StatusOK, state)
}

// ClipboardMonitor shares one XFixes subscription between clipboard reads and writes.
type ClipboardMonitor struct {
	mu      sync.Mutex
	conn    *xgb.Conn
	window  xproto.Window
	state   clipboardState
	changed chan struct{}
	pending map[uint16]chan clipboardState
}

func (m *ClipboardMonitor) connectLocked() error {
	if m.conn != nil {
		return nil
	}
	conn, err := xgb.NewConn()
	if err != nil {
		return err
	}
	window, err := xproto.NewWindowId(conn)
	if err == nil {
		root := xproto.Setup(conn).DefaultScreen(conn).Root
		err = xproto.CreateWindowChecked(conn, 0, window, root, 0, 0, 1, 1, 0, xproto.WindowClassInputOnly, 0,
			xproto.CwEventMask, []uint32{xproto.EventMaskPropertyChange}).Check()
	}
	if err != nil {
		conn.Close()
		return err
	}
	owned, err := subscribeClipboard(conn, window)
	if err != nil {
		conn.Close()
		return err
	}
	m.conn, m.window = conn, window
	m.state = clipboardState{Generation: rand.Text(), Owned: owned}
	m.changed = make(chan struct{})
	m.pending = make(map[uint16]chan clipboardState)
	go m.watch(conn)
	return nil
}

func (m *ClipboardMonitor) snapshot(ctx context.Context, after string) (clipboardState, error) {
	m.mu.Lock()
	if err := m.connectLocked(); err != nil {
		m.mu.Unlock()
		return clipboardState{}, err
	}
	state, changed := m.state, m.changed
	m.mu.Unlock()
	if after == "" || after != state.token() {
		return state, nil
	}

	// The RFB copy key may have only just reached the application.
	timer := time.NewTimer(clipboardChangeWait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return clipboardState{}, ctx.Err()
	case <-changed:
	case <-timer.C:
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.conn == nil {
		return clipboardState{}, errors.New("X11 clipboard monitor disconnected")
	}
	return m.state, nil
}

// written samples after clipboard.Write has confirmed ownership on its own X
// connection. The property notification follows all earlier selection events
// in the monitor's event stream, even when watch hasn't processed them yet.
func (m *ClipboardMonitor) written(ctx context.Context) (clipboardState, error) {
	m.mu.Lock()
	if err := m.connectLocked(); err != nil {
		m.mu.Unlock()
		return clipboardState{}, err
	}
	ready := make(chan clipboardState, 1)
	seq := xproto.ChangeProperty(m.conn, xproto.PropModeReplace, m.window, xproto.AtomInteger, xproto.AtomInteger, 8, 0, nil).Sequence
	pending := m.pending
	pending[seq] = ready
	m.mu.Unlock()
	select {
	case state, ok := <-ready:
		if !ok {
			return clipboardState{}, errors.New("X11 clipboard monitor disconnected")
		}
		return state, nil
	case <-ctx.Done():
		m.mu.Lock()
		delete(pending, seq)
		m.mu.Unlock()
		return clipboardState{}, ctx.Err()
	}
}

func subscribeClipboard(conn *xgb.Conn, window xproto.Window) (bool, error) {
	if err := xfixes.Init(conn); err != nil {
		return false, err
	}
	if _, err := xfixes.QueryVersion(conn, 2, 0).Reply(); err != nil {
		return false, err
	}
	const selection = "CLIPBOARD"
	atom, err := xproto.InternAtom(conn, false, uint16(len(selection)), selection).Reply()
	if err != nil {
		return false, err
	}
	if atom == nil {
		return false, errors.New("X11 returned no clipboard atom")
	}
	const mask = xfixes.SelectionEventMaskSetSelectionOwner | xfixes.SelectionEventMaskSelectionWindowDestroy | xfixes.SelectionEventMaskSelectionClientClose
	if err := xfixes.SelectSelectionInputChecked(conn, window, atom.Atom, mask).Check(); err != nil {
		return false, err
	}
	owner, err := xproto.GetSelectionOwner(conn, atom.Atom).Reply()
	if err != nil {
		return false, err
	}
	if owner == nil {
		return false, errors.New("X11 returned no clipboard ownership reply")
	}
	return owner.Owner != xproto.WindowNone, nil
}

func (m *ClipboardMonitor) watch(conn *xgb.Conn) {
	for {
		event, err := conn.WaitForEvent()
		if event == nil && err == nil {
			break
		}
		m.mu.Lock()
		switch change := event.(type) {
		case xfixes.SelectionNotifyEvent:
			m.state.Revision++
			m.state.Owned = change.Owner != xproto.WindowNone
			close(m.changed)
			m.changed = make(chan struct{})
		case xproto.PropertyNotifyEvent:
			if ready := m.pending[change.Sequence]; ready != nil && change.Atom == xproto.AtomInteger && change.Window == m.window {
				ready <- m.state
				delete(m.pending, change.Sequence)
			}
		}
		m.mu.Unlock()
	}
	m.mu.Lock()
	m.conn = nil
	m.state = clipboardState{}
	close(m.changed)
	for _, ready := range m.pending {
		close(ready)
	}
	m.mu.Unlock()
}
