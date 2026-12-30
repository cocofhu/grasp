package desktop

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
)

func tabReply(msg map[string]any, tab string) string {
	id, _ := json.Marshal(msg["id"])
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"structuredContent":{"tabId":%q}}}`, id, tab)
}

func TestManagedTabsUseChromeIdentityAndKeepBackgroundFocus(t *testing.T) {
	_, _, ctl := newMCP(t, true)
	proxy := func(chat string, created int, tab string) *browserHarness {
		return startBrowserProxy(t, context.Background(), &BrowserProxy{Chat: chat, Control: ctl, RouteTabs: true}, func(msg map[string]any) string {
			name, args := toolOf(msg)
			switch name {
			case "get_tab_id":
				if args["pageId"] == float64(created) {
					return tabReply(msg, tab)
				}
				return tabReply(msg, "A")
			case "new_page":
				return fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"result":{"structuredContent":{"pages":[{"id":%d,"selected":true}]}}}`, created)
			}
			return okReply(msg)
		})
	}
	// Both MCP processes call their own tab 2. B sees A's tab as 7.
	a, b := proxy("a", 2, "A"), proxy("b", 2, "B")
	for _, h := range []*browserHarness{a, b} {
		h.call(1, "new_page", `{"url":"about:blank"}`)
		if args := expectTool(t, h.next(), "new_page", 1); args["background"] != true {
			t.Fatal(args)
		}
		if name, _ := toolOf(h.next()); name != "get_tab_id" {
			t.Fatal(name)
		}
		h.response(1)
	}
	if ctl.load().Input != nil {
		t.Fatal("background creation reserved desktop")
	}
	a.call(2, "select_page", `{"pageId":2,"bringToFront":true}`)
	expectTool(t, a.next(), "select_page", 2)
	a.response(2)
	b.call(2, "select_page", `{"pageId":2}`)
	if args := expectTool(t, b.next(), "select_page", 2); args["bringToFront"] != nil {
		t.Fatal("implicit focus change")
	}
	b.response(2)
	b.call(3, "click", `{"pageId":2}`)
	expectTool(t, b.next(), "click", 3)
	b.response(3)
	b.call(4, "close_page", `{"pageId":7}`)
	assertBrowserRefused(t, b.response(4), "Another chat")
	b.next()
	b.call(5, "select_page", `{"pageId":2,"bringToFront":true}`)
	assertBrowserRefused(t, b.response(5), "Another chat")
	b.call(6, "new_page", `{"url":"about:blank","background":false}`)
	assertBrowserRefused(t, b.response(6), "Another chat")
	b.quiet()
	a.call(3, "close_page", `{"pageId":2}`)
	expectTool(t, a.next(), "close_page", 3)
	a.response(3)
	unlock, err := (&BrowserProxy{Control: ctl}).tabLock("A")
	if err != nil {
		t.Fatal(err)
	}
	unlock()
}

func TestSharedPageCallsOverlapButReleaseByResponseID(t *testing.T) {
	_, _, ctl := newMCP(t, true)
	p := &BrowserProxy{Chat: "a", Control: ctl, RouteTabs: true}
	h := startBrowserProxy(t, context.Background(), p, func(msg map[string]any) string {
		name, args := toolOf(msg)
		if name == "get_tab_id" {
			return tabReply(msg, fmt.Sprint(args["pageId"]))
		}
		return ""
	})
	for i := 1; i <= 2; i++ {
		h.call(i, "click", fmt.Sprintf(`{"pageId":%d}`, i))
		h.next()
		expectTool(t, h.next(), "click", float64(i))
	}
	h.writeChild(`{"jsonrpc":"2.0","method":"notifications/progress","params":{}}`)
	if _, err := h.agentOut.ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	h.writeChild(`{"jsonrpc":"2.0","id":2,"result":{}}`)
	h.response(2)
	if _, err := p.tabLock("1"); err == nil {
		t.Fatal("released a call on a different page")
	}
	unlock, err := p.tabLock("2")
	if err != nil {
		t.Fatal(err)
	}
	unlock()
	_ = h.childOut.Close()
	if err := <-h.done; err != nil {
		t.Fatal(err)
	}
	unlock, err = p.tabLock("1")
	if err != nil {
		t.Fatal(err)
	}
	unlock()
}

func TestBrowserHandoffNeedsSuccessfulObservation(t *testing.T) {
	_, _, ctl := newMCP(t, true)
	release, err := ctl.beginInput("a")
	if err != nil {
		t.Fatal(err)
	}
	release()
	h := startBrowserProxy(t, context.Background(), &BrowserProxy{Chat: "a", Control: ctl, RouteTabs: true}, func(msg map[string]any) string {
		if name, _ := toolOf(msg); name == "get_tab_id" {
			return tabReply(msg, "a")
		}
		if msg["id"] == float64(2) {
			return `{"jsonrpc":"2.0","id":2,"result":{"isError":true}}`
		}
		return okReply(msg)
	})
	if _, err = ctl.Set(HolderUser, "viewer"); err != nil {
		t.Fatal(err)
	}
	h.call(1, "take_snapshot", `{"pageId":1}`)
	assertBrowserRefused(t, h.response(1), "user")
	if _, err = ctl.Set(HolderAgent, "viewer"); err != nil {
		t.Fatal(err)
	}
	h.call(2, "take_snapshot", `{"pageId":1}`)
	h.response(2)
	h.call(3, "click", `{"pageId":1}`)
	assertBrowserRefused(t, h.response(3), "snapshot")
	h.call(4, "take_snapshot", `{"pageId":1}`)
	h.response(4)
	h.call(5, "click", `{"pageId":1}`)
	if h.response(5)["result"].(map[string]any)["isError"] == true {
		t.Fatal("fresh snapshot not acknowledged")
	}
}

func TestBlenderSerializesOnlyInFlightTools(t *testing.T) {
	_, _, ctl := newMCP(t, true)
	a := startBrowserProxy(t, context.Background(), &BrowserProxy{Chat: "a", Control: ctl, Blender: true}, func(map[string]any) string { return "" })
	b := startBrowserProxy(t, context.Background(), &BrowserProxy{Chat: "b", Control: ctl, Blender: true}, nil)
	a.call(1, "execute_blender_code", `{}`)
	expectTool(t, a.next(), "execute_blender_code", 1)
	a.writeChild(`{"jsonrpc":"2.0","method":"notifications/progress","params":{}}`)
	if _, err := a.agentOut.ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	b.call(1, "execute_blender_code", `{}`)
	assertBrowserRefused(t, b.response(1), "Blender")
	release, err := ctl.beginInput("other")
	if err != nil {
		t.Fatal("Blender took the keyboard", err)
	}
	defer release()
	a.writeChild(`{"jsonrpc":"2.0","id":1,"result":{}}`)
	a.response(1)
	b.call(2, "execute_blender_code", `{}`)
	expectTool(t, b.next(), "execute_blender_code", 2)
	b.response(2)
	if _, err = ctl.Set(HolderUser, "viewer"); err != nil {
		t.Fatal(err)
	}
	b.call(3, "execute_blender_code", `{}`)
	assertBrowserRefused(t, b.response(3), "user")
}

func TestCancelledBrowserLookupCannotDispatchLateClick(t *testing.T) {
	_, _, ctl := newMCP(t, true)
	p := &BrowserProxy{Chat: "a", Control: ctl, RouteTabs: true}
	h := startBrowserProxy(t, context.Background(), p, func(map[string]any) string { return "" })
	h.call(4, "click", `{"pageId":3}`)
	lookup := h.next()
	h.send(`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":4}}`)
	if h.next()["method"] != "notifications/cancelled" {
		t.Fatal("cancellation not forwarded")
	}
	h.writeChild(tabReply(lookup, "tab"))
	h.quiet()
}
