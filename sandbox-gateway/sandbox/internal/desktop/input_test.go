package desktop

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"backend/internal/i18n"
)

func TestDesktopInputReservationBetweenChats(t *testing.T) {
	s, fr, control := newMCP(t, true)
	now := time.Now()
	clock := func() time.Time { return now }
	control.now = clock
	s.Chat = "one"
	if result := callTool(s, "key", `{"keys":"Tab"}`); result.IsError {
		t.Fatal(result)
	}
	other := *s
	other.Chat = "two"
	other.Control = NewControlStore(s.Paths, clock)
	count := len(fr.calls)
	if result := callTool(&other, "key", `{"keys":"Tab"}`); !result.IsError || text(result) != i18n.T(i18n.DesktopChatBusy) || len(fr.calls) != count {
		t.Fatalf("a second chat changed the desktop: %+v", result)
	}
	if result := callTool(&other, "list_windows", `{}`); result.IsError {
		t.Fatal("observer lost read access", result)
	}
	if result := callTool(s, "key", `{"keys":"Tab"}`); result.IsError {
		t.Fatal("owner could not renew the reservation", result)
	}
	now = now.Add(ControlTTL)
	if result := callTool(&other, "key", `{"keys":"Tab"}`); result.IsError {
		t.Fatal("reservation never released", result)
	}
}

func TestBrowserAndDesktopShareInputReservation(t *testing.T) {
	s, fr, ctl := newMCP(t, true)
	var offset atomic.Int64
	origin := time.Now()
	clock := func() time.Time { return origin.Add(time.Duration(offset.Load())) }
	ctl.now = clock
	s.Chat = "other"
	proxy := &BrowserProxy{Chat: "browser", Control: NewControlStore(s.Paths, clock)}
	h := startBrowserProxy(t, context.Background(), proxy, func(map[string]any) string { return "" })
	h.call(1, "navigate_page", `{"url":"about:blank"}`)
	h.next()
	offset.Add(int64(ControlTTL * 2))
	if r := callTool(s, "key", `{"keys":"Tab"}`); !r.IsError || len(fr.calls) != 0 {
		t.Fatal("a slow browser call lost its lock")
	}
	h.writeChild(`{"jsonrpc":"2.0","id":1,"result":{"content":[]}}`)
	h.response(1)
	if r := callTool(s, "key", `{"keys":"Tab"}`); !r.IsError {
		t.Fatal("a completed call did not renew its reservation")
	}
	s.Chat = "browser"
	if r := callTool(s, "key", `{"keys":"Tab"}`); r.IsError {
		t.Fatal("the desktop and browser of one chat cannot cooperate", r)
	}
	offset.Add(int64(ControlTTL))
	s.Chat = "other"
	if r := callTool(s, "key", `{"keys":"Tab"}`); r.IsError {
		t.Fatal("a new chat could not take over", r)
	}
	for _, name := range []string{"navigate_page", "select_page", "close_page", "take_snapshot"} {
		h.call(2, name, `{"pageId":11,"bringToFront":true}`)
		assertBrowserRefused(t, h.response(2), "Another chat")
	}
	h.quiet()
	if _, err := ctl.Set(HolderUser, "viewer"); err != nil {
		t.Fatal(err)
	}
	h.call(3, "new_page", `{"url":"about:blank"}`)
	assertBrowserRefused(t, h.response(3), "user")
	h.quiet()
}

func assertBrowserRefused(t *testing.T, reply map[string]any, want string) {
	t.Helper()
	result := reply["result"].(map[string]any)
	content := result["content"].([]any)[0].(map[string]any)
	if result["isError"] != true || !strings.Contains(content["text"].(string), want) {
		t.Fatalf("expected refusal mentioning %q, received %v", want, reply)
	}
}
