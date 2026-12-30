package desktop

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"syscall"

	"backend/internal/i18n"
)

// The proxy keeps forwarding cancellations and notifications while a tool is
// running. Each reply releases only the resources held by its own request.
type toolReply func([]byte) error

type browserReply struct {
	Error  json.RawMessage `json:"error"`
	Result struct {
		IsError bool `json:"isError"`
		Data    struct {
			Tab   string `json:"tabId"`
			Pages []struct {
				ID       int  `json:"id"`
				Selected bool `json:"selected"`
			} `json:"pages"`
		} `json:"structuredContent"`
	} `json:"result"`
}

func (r browserReply) ok() bool {
	return (len(r.Error) == 0 || string(r.Error) == "null") && !r.Result.IsError
}

func (p *BrowserProxy) send(child io.Writer, id, line []byte, done toolReply) error {
	p.mu.Lock()
	if p.stopped || p.pending[string(id)] != nil {
		p.mu.Unlock()
		_ = done(nil)
		return errors.New("closed MCP or duplicate request id")
	}
	p.pending[string(id)] = done
	p.mu.Unlock()
	_, err := child.Write(line)
	return err
}

func (p *BrowserProxy) reply(line []byte) (bool, error) {
	if p.Chat == "" {
		return false, nil
	}
	var response struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
	}
	if json.Unmarshal(line, &response) != nil || response.Method != "" || len(response.ID) == 0 {
		return false, nil
	}
	p.mu.Lock()
	done := p.pending[string(response.ID)]
	delete(p.pending, string(response.ID))
	p.mu.Unlock()
	if done == nil {
		return false, nil
	}
	return true, done(line)
}

func (p *BrowserProxy) shutdown() {
	p.mu.Lock()
	p.stopped = true
	pending, tabs := p.pending, p.tabs
	p.pending, p.tabs, p.resolving = nil, nil, nil
	p.mu.Unlock()
	for _, done := range pending {
		_ = done(nil)
	}
	for _, tab := range tabs {
		tab.release()
	}
}

func refuse(out io.Writer, id json.RawMessage, err error) error {
	return json.NewEncoder(out).Encode(rpcResponse{JSONRPC: "2.0", ID: id, Result: errResult(err.Error())})
}

func (p *BrowserProxy) privateCall(child io.Writer, name string, args map[string]int, done toolReply) error {
	id, _ := json.Marshal("grasp-" + name + "-" + rand.Text())
	line, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": json.RawMessage(id), "method": "tools/call",
		"params": map[string]any{"name": name, "arguments": args},
	})
	return p.send(child, id, append(line, '\n'), done)
}

// The pinned Chrome DevTools server numbers pages separately per connection.
// Resolve that local number through its interop tool, never through page order,
// title or URL. The lookup is private and must not select the page.
func (p *BrowserProxy) resolveTab(child io.Writer, page int, cancel func(), next func(string) error) error {
	return p.privateCall(child, "get_tab_id", map[string]int{"pageId": page}, func(raw []byte) error {
		if raw == nil {
			cancel()
			return nil
		}
		var r browserReply
		if json.Unmarshal(raw, &r) != nil || !r.ok() {
			return next("")
		}
		return next(r.Result.Data.Tab)
	})
}

func (p *BrowserProxy) tabLock(tab string) (func(), error) {
	if tab == "" {
		return nil, errors.New(i18n.T(i18n.DesktopTabMissing))
	}
	unlock, err := p.Control.lock(fmt.Sprintf(".tab-%x", []byte(tab)), syscall.LOCK_EX|syscall.LOCK_NB)
	if err != nil {
		return nil, errors.New(i18n.T(i18n.DesktopTabBusy))
	}
	return unlock, nil
}

// A cancellation may arrive before the original call reaches Chrome. In
// that case the child cannot cancel it and the proxy must not dispatch it.
func (p *BrowserProxy) cancelLookup(line []byte) {
	var msg struct {
		Method string `json:"method"`
		Params struct {
			ID json.RawMessage `json:"requestId"`
		} `json:"params"`
	}
	if json.Unmarshal(line, &msg) == nil && msg.Method == "notifications/cancelled" {
		p.mu.Lock()
		delete(p.resolving, string(msg.Params.ID))
		p.mu.Unlock()
	}
}

func (p *BrowserProxy) managed(call *toolCall, line []byte, child, out io.Writer) error {
	id := call.msg["id"]
	if len(id) == 0 {
		return nil
	}
	if p.Control.Read().Holder == HolderUser {
		return refuse(out, id, errors.New(i18n.T(i18n.DesktopUserControl)))
	}
	if p.Blender {
		release, err := p.Control.lock(".blender", syscall.LOCK_EX|syscall.LOCK_NB)
		if err != nil {
			return refuse(out, id, errors.New(i18n.T(i18n.DesktopBlenderBusy)))
		}
		return p.send(child, id, line, func(reply []byte) error {
			release()
			if reply == nil {
				return nil
			}
			_, err := out.Write(reply)
			return err
		})
	}
	page, hasPage := intArg(call.args, "pageId")
	front := !p.RouteTabs || string(call.args["bringToFront"]) == "true"
	if p.RouteTabs && call.name == "new_page" {
		if _, set := call.args["background"]; !set {
			call.args["background"] = json.RawMessage("true")
			var err error
			if line, err = call.encode(); err != nil {
				return err
			}
		}
		front = string(call.args["background"]) != "true"
	} else if !hasPage && call.name != "list_pages" {
		// Tools with no explicit target may affect the whole browser.
		front = true
	}
	action := desktopAction{chat: p.Chat, front: front}
	switch call.name {
	case "take_snapshot", "take_screenshot":
		action.observe = true
	case "new_page", "list_pages", "get_tab_id", "select_page",
		"list_console_messages", "get_console_message", "list_network_requests", "get_network_request":
		// These tools do not dispatch input to the page.
	default:
		// A click, key or script can open a popup even on a background tab.
		// Unrecognized tools must also respect the foreground reservation.
		action.mayFocus = true
	}
	p.mu.Lock()
	owned := p.tabs[page]
	p.mu.Unlock()
	if owned != nil {
		action.tab = owned.id
	}
	if !p.RouteTabs || !hasPage || owned != nil || call.name == "get_tab_id" || call.name == "new_page" {
		return p.runBrowserCall(call, line, child, out, action, func() {})
	}
	// Bind the lookup to the prompt before sending any private requests.
	turn, err := p.Control.browserTurn(p.Chat)
	if err != nil {
		return refuse(out, id, err)
	}
	action.turn = turn
	p.mu.Lock()
	if p.stopped {
		p.mu.Unlock()
		return nil
	}
	p.resolving[string(id)] = &action
	p.mu.Unlock()
	return p.resolveTab(child, page, func() {}, func(tab string) error {
		p.mu.Lock()
		if p.resolving[string(id)] != &action {
			p.mu.Unlock()
			return nil
		}
		delete(p.resolving, string(id))
		p.mu.Unlock()
		release, err := p.sharedTab(tab)
		if err != nil {
			return refuse(out, id, err)
		}
		action.tab = tab
		return p.runBrowserCall(call, line, child, out, action, release)
	})
}

func (p *BrowserProxy) runBrowserCall(call *toolCall, line []byte, child, out io.Writer, action desktopAction, unlock func()) error {
	id := call.msg["id"]
	var observed func()
	if action.observe && action.tab != "" {
		observed = p.Control.observation(p.Chat, action.tab)
	}
	done, err := p.Control.beginAction(action)
	if err != nil {
		unlock()
		return refuse(out, id, err)
	}
	if p.RouteTabs && call.name == "new_page" {
		return p.openTab(child, out, id, line, done)
	}
	var before map[int]*browserTab
	if p.RouteTabs {
		switch call.name {
		case "list_pages", "close_page", "select_page":
			before = p.trackedTabs()
		}
	}
	return p.send(child, id, line, func(raw []byte) error {
		done()
		unlock()
		if raw == nil {
			return nil
		}
		var r browserReply
		if (observed != nil || len(before) != 0) && json.Unmarshal(raw, &r) == nil && r.ok() {
			if observed != nil {
				observed()
			}
			p.reconcileTabs(before, r)
		}
		_, err := out.Write(raw)
		return err
	})
}
