package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"syscall"
	"time"

	"backend/internal/i18n"
)

type browserTab struct {
	id      string
	release func()
}

// Chrome publishes the tab before new_page finishes loading. While any
// creation is outstanding, an unclaimed target cannot safely be assumed to
// be a shared page. Other creations and work on known tabs can still run.
func (p *BrowserProxy) sharedTab(tab string) (func(), error) {
	probe, err := p.Control.lock(".opening", syscall.LOCK_EX|syscall.LOCK_NB)
	if err != nil {
		return nil, errors.New(i18n.T(i18n.DesktopTabBusy))
	}
	probe()
	return p.tabLock(tab)
}

func (p *BrowserProxy) openTab(child, out io.Writer, id, line []byte, done func()) error {
	finish, err := p.Control.lock(".opening", syscall.LOCK_SH|syscall.LOCK_NB)
	if err != nil {
		done()
		return refuse(out, id, errors.New(i18n.T(i18n.DesktopTabBusy)))
	}
	before := p.trackedTabs()
	unclaimed := func() error {
		finish()
		return refuse(out, id, errors.New(i18n.T(i18n.DesktopTabUnclaimed)))
	}
	return p.send(child, id, line, func(raw []byte) error {
		done()
		if raw == nil {
			finish()
			return nil
		}
		var r browserReply
		if json.Unmarshal(raw, &r) != nil || !r.ok() {
			finish()
			_, err := out.Write(raw)
			return err
		}
		p.reconcileTabs(before, r)
		for _, page := range r.Result.Data.Pages {
			if page.Selected {
				return p.resolveTab(child, page.ID, finish, func(tab string) error {
					if !p.claimTab(page.ID, tab) {
						return unclaimed()
					}
					finish()
					_, err := out.Write(raw)
					return err
				})
			}
		}
		return unclaimed()
	})
}

func (p *BrowserProxy) claimTab(page int, tab string) bool {
	release, err := p.tabLock(tab)
	if err != nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stopped {
		release()
		return false
	}
	if prior := p.tabs[page]; prior != nil {
		prior.release()
	}
	p.tabs[page] = &browserTab{id: tab, release: release}
	return true
}

func (p *BrowserProxy) trackedTabs() map[int]*browserTab {
	p.mu.Lock()
	defer p.mu.Unlock()
	return maps.Clone(p.tabs)
}

// Only a complete page list is authoritative. Chrome can report a successful
// close_page tool call while keeping the last remaining tab open. Comparing
// against the pre-call snapshot also protects a newer tab with a reused ID.
func (p *BrowserProxy) reconcileTabs(before map[int]*browserTab, r browserReply) {
	if len(before) == 0 || r.Result.Data.Pages == nil {
		return
	}
	for _, page := range r.Result.Data.Pages {
		delete(before, page.ID)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for page, tab := range before {
		if p.tabs[page] == tab {
			delete(p.tabs, page)
			tab.release()
		}
	}
}

// A user may close a page without another MCP call ever arriving. Query
// the pinned server only for idle connections with outstanding tab locks.
func (p *BrowserProxy) watchTabs(ctx context.Context, child io.Writer) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			p.checkTabs(child)
		}
	}
}

func (p *BrowserProxy) checkTabs(child io.Writer) {
	p.mu.Lock()
	idle := len(p.pending) == 0 && len(p.tabs) != 0
	p.mu.Unlock()
	if !idle || p.Control.Read().Holder == HolderUser {
		return
	}
	before := p.trackedTabs()
	_ = p.privateCall(child, "list_pages", map[string]int{}, func(raw []byte) error {
		var r browserReply
		if json.Unmarshal(raw, &r) == nil && r.ok() {
			p.reconcileTabs(before, r)
		}
		return nil
	})
}
