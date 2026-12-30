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
	for _, release := range tabs {
		release()
	}
}

func refuse(out io.Writer, id json.RawMessage, err error) error {
	return json.NewEncoder(out).Encode(rpcResponse{JSONRPC: "2.0", ID: id, Result: errResult(err.Error())})
}

// The pinned Chrome DevTools server numbers pages separately per connection.
// Resolve that local number through its interop tool, never through page order,
// title or URL. The lookup is private and must not select the page.
func (p *BrowserProxy) resolveTab(child io.Writer, page int, next func(string) error) error {
	id, _ := json.Marshal("grasp-tab-" + rand.Text())
	line, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": json.RawMessage(id), "method": "tools/call",
		"params": map[string]any{"name": "get_tab_id", "arguments": map[string]int{"pageId": page}},
	})
	return p.send(child, id, append(line, '\n'), func(raw []byte) error {
		if raw == nil {
			return nil
		}
		var r browserReply
		if json.Unmarshal(raw, &r) != nil || !r.ok() {
			return next("")
		}
		return next(r.Result.Data.Tab)
	})
}

// A newly opened tab belongs to this MCP connection until close or exit.
// A pre-existing tab is shared, with exclusive access for one call at a time.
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

func (p *BrowserProxy) rememberTab(child, out io.Writer, id, raw []byte, page int) error {
	return p.resolveTab(child, page, func(tab string) error {
		release, err := p.tabLock(tab)
		if err != nil {
			// The page already exists. Preserve the successful result so
			// the caller does not retry the navigation as a new action.
			_, writeErr := out.Write(raw)
			return writeErr
		}
		p.mu.Lock()
		if p.stopped {
			p.mu.Unlock()
			release()
			return nil
		}
		if prior := p.tabs[page]; prior != nil {
			prior()
		}
		p.tabs[page] = release
		p.mu.Unlock()
		_, err = out.Write(raw)
		return err
	})
}

func (p *BrowserProxy) forgetTab(page int) {
	p.mu.Lock()
	release := p.tabs[page]
	delete(p.tabs, page)
	p.mu.Unlock()
	if release != nil {
		release()
	}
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
	run := func(unlock func()) error {
		return p.runBrowserCall(call, line, child, out, page, front, unlock)
	}
	p.mu.Lock()
	owned := p.tabs[page] != nil
	p.mu.Unlock()
	if !p.RouteTabs || !hasPage || owned || call.name == "get_tab_id" {
		return run(func() {})
	}
	p.mu.Lock()
	if p.stopped {
		p.mu.Unlock()
		return nil
	}
	p.resolving[string(id)] = true
	p.mu.Unlock()
	return p.resolveTab(child, page, func(tab string) error {
		p.mu.Lock()
		active := p.resolving[string(id)]
		delete(p.resolving, string(id))
		p.mu.Unlock()
		if !active {
			return nil
		}
		release, err := p.tabLock(tab)
		if err != nil {
			return refuse(out, id, err)
		}
		return run(release)
	})
}

func (p *BrowserProxy) runBrowserCall(call *toolCall, line []byte, child, out io.Writer, page int, front bool, unlock func()) error {
	id := call.msg["id"]
	state := p.Control.load()
	if p.Control.effective(state.Clients).Holder == HolderUser {
		unlock()
		return refuse(out, id, errors.New(i18n.T(i18n.DesktopUserControl)))
	}
	var observed func()
	if call.name == "take_snapshot" || call.name == "take_screenshot" {
		observed = p.Control.observation(p.Chat)
	} else if owner := state.Input; owner != nil && owner.Chat == p.Chat && owner.Review != "" && owner.Expires.After(p.Control.now()) && call.name != "list_pages" {
		unlock()
		return refuse(out, id, errors.New(i18n.T(i18n.DesktopReview)))
	}
	if front {
		done, err := p.Control.beginInput(p.Chat)
		if err != nil {
			unlock()
			return refuse(out, id, err)
		}
		release := unlock
		unlock = func() { done(); release() }
	}
	return p.send(child, id, line, func(raw []byte) error {
		unlock()
		if raw == nil {
			return nil
		}
		var r browserReply
		if (observed != nil || call.name == "close_page" || call.name == "new_page") && json.Unmarshal(raw, &r) == nil && r.ok() {
			if observed != nil {
				observed()
			}
			if call.name == "close_page" {
				p.forgetTab(page)
			}
			if p.RouteTabs && call.name == "new_page" {
				for _, created := range r.Result.Data.Pages {
					if created.Selected {
						return p.rememberTab(child, out, id, raw, created.ID)
					}
				}
			}
		}
		_, err := out.Write(raw)
		return err
	})
}
