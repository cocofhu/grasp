package desktop

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

func tabPages(id any, pages string) string {
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":%v,"result":{"structuredContent":{"pages":%s}}}`, id, pages)
}

func tabEcho(msg map[string]any) string {
	if name, args := toolOf(msg); name == "get_tab_id" {
		return tabReply(msg, fmt.Sprint(args["pageId"]))
	}
	return okReply(msg)
}

func TestExistingTabProtectedBetweenCalls(t *testing.T) {
	s, _, ctl := newMCP(t, true)
	t.Setenv("GRASP_DESKTOP_RUN_DIR", s.Paths.RunDir)
	a := startBrowserProxy(t, context.Background(), &BrowserProxy{Chat: fmt.Sprintf("%x", sha256.Sum256([]byte("A"))), Control: ctl, RouteTabs: true}, tabEcho)
	b := startBrowserProxy(t, context.Background(), &BrowserProxy{Chat: "b", Control: ctl, RouteTabs: true}, func(m map[string]any) string {
		if name, _ := toolOf(m); name == "get_tab_id" {
			return tabReply(m, "1")
		}
		return okReply(m)
	})
	for i, action := range []string{"select_page", "navigate_page"} {
		args := `{"pageId":1,"bringToFront":true}`
		if i != 0 {
			args = `{"pageId":1,"url":"about:blank"}`
		}
		a.call(1, action, args)
		a.next()
		expectTool(t, a.next(), action, 1)
		a.response(1)
		for _, name := range []string{"navigate_page", "close_page"} {
			b.call(2, name, `{"pageId":9}`)
			if name, _ := toolOf(b.next()); name != "get_tab_id" {
				t.Fatal(name)
			}
			assertBrowserRefused(t, b.response(2), "Another chat")
		}
		b.quiet()
		ReleaseChat("A")
	}
	b.call(3, "navigate_page", `{"pageId":9}`)
	b.next()
	expectTool(t, b.next(), "navigate_page", 3)
	b.response(3)
}

func TestBrowserLookupCannotCrossTurnBoundary(t *testing.T) {
	s, _, ctl := newMCP(t, true)
	t.Setenv("GRASP_DESKTOP_RUN_DIR", s.Paths.RunDir)
	key := fmt.Sprintf("%x", sha256.Sum256([]byte("A")))
	h := startBrowserProxy(t, context.Background(), &BrowserProxy{Chat: key, Control: ctl, RouteTabs: true}, func(map[string]any) string { return "" })
	h.call(1, "select_page", `{"pageId":1,"bringToFront":true}`)
	first := h.next()
	ReleaseChat("A") // No input owner yet. The same worker accepts another turn.
	h.call(2, "select_page", `{"pageId":2,"bringToFront":true}`)
	second := h.next()
	h.writeChild(tabReply(first, "stale"))
	assertBrowserRefused(t, h.response(1), "ended")
	h.quiet()
	if ctl.load().Input != nil {
		t.Fatal("late lookup regained the foreground")
	}
	ReleaseChat("other")
	h.writeChild(tabReply(second, "live"))
	req := h.next()
	expectTool(t, req, "select_page", 2)
	h.writeChild(okReply(req))
	h.response(2)
	if ctl.load().Input.Chat != key {
		t.Fatal("new turn lost its reservation")
	}
}

func TestCreatedTabProtectedFromDispatchUntilClaim(t *testing.T) {
	_, _, ctl := newMCP(t, true)
	a := startBrowserProxy(t, context.Background(), &BrowserProxy{Chat: "a", Control: ctl, RouteTabs: true}, func(map[string]any) string { return "" })
	b := startBrowserProxy(t, context.Background(), &BrowserProxy{Chat: "b", Control: ctl, RouteTabs: true}, tabEcho)
	denied := func() {
		b.call(1, "click", `{"pageId":2}`)
		b.next()
		assertBrowserRefused(t, b.response(1), "Another chat")
	}
	a.call(1, "new_page", `{"url":"https://example.org/"}`)
	expectTool(t, a.next(), "new_page", 1)
	denied()
	a.writeChild(tabPages(1, `[{"id":4,"selected":true}]`))
	lookup := a.next()
	denied()
	a.writeChild(tabReply(lookup, "2"))
	a.response(1)
	denied()
	b.call(2, "click", `{"pageId":3}`)
	b.next()
	expectTool(t, b.next(), "click", 2)
	b.response(2)
}

func TestFailedTabClaimAndDisconnectReleaseCreationBarrier(t *testing.T) {
	_, _, ctl := newMCP(t, true)
	p := &BrowserProxy{Chat: "a", Control: ctl, RouteTabs: true}
	h := startBrowserProxy(t, context.Background(), p, func(map[string]any) string { return "" })
	checkFree := func() {
		release, err := p.sharedTab("other")
		if err != nil {
			t.Fatal(err)
		}
		release()
	}
	for i := 1; i <= 4; i++ {
		h.call(i, "new_page", `{"url":"about:blank"}`)
		h.next()
		switch i {
		case 1:
			h.writeChild(tabPages(i, `[]`))
			assertBrowserRefused(t, h.response(i), "ownership")
		case 2:
			h.writeChild(tabPages(i, `[{"id":2,"selected":true}]`))
			h.writeChild(tabReply(h.next(), ""))
			assertBrowserRefused(t, h.response(i), "ownership")
		case 3:
			h.writeChild(`{"jsonrpc":"2.0","id":3,"result":{"isError":true}}`)
			if h.response(3)["result"].(map[string]any)["isError"] != true {
				t.Fatal("lost navigation error")
			}
		case 4:
			h.writeChild(tabPages(i, `[{"id":2,"selected":true}]`))
			h.next()
			_ = h.childOut.Close()
			if err := <-h.done; err != nil {
				t.Fatal(err)
			}
		}
		checkFree()
	}
}

func TestExternalTabCloseAndLatePageList(t *testing.T) {
	_, _, ctl := newMCP(t, true)
	p := &BrowserProxy{Chat: "a", Control: ctl, RouteTabs: true}
	h := startBrowserProxy(t, context.Background(), p, func(m map[string]any) string {
		name, _ := toolOf(m)
		switch name {
		case "new_page", "close_page": // The last tab was not closed.
			return tabPages(m["id"], `[{"id":2,"selected":true}]`)
		case "list_pages":
			return tabPages(m["id"], `[{"id":5,"selected":true}]`)
		}
		return tabEcho(m)
	})
	open := func() {
		h.call(1, "new_page", `{"url":"about:blank"}`)
		h.response(1)
		if len(p.trackedTabs()) != 1 {
			t.Fatal("missing new page")
		}
	}
	open()
	h.call(2, "close_page", `{"pageId":2}`)
	h.response(2)
	if len(p.trackedTabs()) != 1 {
		t.Fatal("lost the last open tab")
	}
	var child bytes.Buffer
	p.checkTabs(&child)
	var lookup map[string]any
	if err := json.Unmarshal(child.Bytes(), &lookup); err != nil {
		t.Fatal(err)
	}
	h.call(3, "list_pages", `{}`)
	h.response(3)
	if len(p.trackedTabs()) != 0 {
		t.Fatal("retained a tab closed by the viewer")
	}
	open()
	reply := func() {
		t.Helper()
		id, _ := json.Marshal(lookup["id"])
		if handled, err := p.reply([]byte(tabPages(string(id), `[{"id":3}]`))); !handled || err != nil {
			t.Fatal(handled, err)
		}
	}
	reply()
	if len(p.trackedTabs()) != 1 {
		t.Fatal("stale list released a new tab")
	}
	child.Reset()
	p.checkTabs(&child)
	if err := json.Unmarshal(child.Bytes(), &lookup); err != nil {
		t.Fatal(err)
	}
	reply()
	if len(p.trackedTabs()) != 0 {
		t.Fatal("idle connection retained tab lock")
	}
	unlock, err := p.tabLock("2")
	if err != nil {
		t.Fatal(err)
	}
	unlock()
}

func TestBackgroundMutationAndReservationExpiry(t *testing.T) {
	_, _, ctl := newMCP(t, true)
	now := time.Now()
	ctl.now = func() time.Time { return now }
	start := func(chat string) (func(), error) {
		t.Helper()
		turn, err := ctl.browserTurn(chat)
		if err != nil {
			t.Fatal(err)
		}
		return ctl.beginAction(desktopAction{chat: chat, turn: turn, tab: "same", mayFocus: true})
	}
	release, err := start("one")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = ctl.beginInput("two"); err == nil {
		t.Fatal("foreground interrupted a potential popup")
	}
	release()
	now = now.Add(chatInputTTL - time.Second)
	if _, err = start("two"); err == nil {
		t.Fatal("existing page was released early")
	}
	now = now.Add(time.Second)
	release, err = start("two")
	if err != nil {
		t.Fatal(err)
	}
	release()
}
