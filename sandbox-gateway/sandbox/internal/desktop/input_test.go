package desktop

import (
	"context"
	"crypto/sha256"
	"fmt"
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
	now = now.Add(5*time.Minute - time.Second)
	if result := callTool(&other, "key", `{"keys":"Tab"}`); !result.IsError || text(result) != i18n.T(i18n.DesktopChatBusy, 5) || len(fr.calls) != count {
		t.Fatalf("a second chat changed the desktop: %+v", result)
	}
	if result := callTool(&other, "list_windows", `{}`); result.IsError {
		t.Fatal("observer lost read access", result)
	}
	if result := callTool(s, "key", `{"keys":"Tab"}`); result.IsError {
		t.Fatal("owner could not renew the reservation", result)
	}
	now = now.Add(5 * time.Minute)
	if result := callTool(&other, "key", `{"keys":"Tab"}`); result.IsError {
		t.Fatal("reservation never released", result)
	}
}

func TestUserHandoffRenewsOriginalChat(t *testing.T) {
	for _, duration := range []time.Duration{2 * time.Minute, 5 * time.Minute, 8 * time.Minute} {
		t.Run(duration.String(), func(t *testing.T) {
			now := time.Now()
			s, fr, control := newMCP(t, true)
			fr.out["import -silent"] = []byte("PNG")
			control.now = func() time.Time { return now }
			press := func(chat string) toolResult {
				s.Chat = chat
				return callTool(s, "key", `{"keys":"Tab"}`)
			}
			if result := press("one"); result.IsError {
				t.Fatal(result)
			}
			// The viewer renews independently of the chat that last used the desktop.
			for elapsed := time.Duration(0); elapsed < duration; elapsed += 10 * time.Second {
				if _, err := control.Set(HolderUser, "viewer"); err != nil {
					t.Fatal(err)
				}
				now = now.Add(10 * time.Second)
			}
			if result := press("one"); !result.IsError || text(result) != i18n.T(i18n.DesktopUserControl) {
				t.Fatalf("user should still have control: %+v", result)
			}
			if _, err := control.Set(HolderAgent, "viewer"); err != nil {
				t.Fatal(err)
			}
			now = now.Add(5*time.Minute - time.Second)
			if result := press("two"); !result.IsError {
				t.Fatalf("another chat stole the returned desktop: %+v", result)
			}
			if result := press("one"); text(result) != i18n.T(i18n.DesktopReview) {
				t.Fatalf("replayed stale input: %+v", result)
			}
			if result := callTool(s, "screenshot", `{}`); result.IsError {
				t.Fatal(result)
			}
			if result := press("one"); result.IsError {
				t.Fatalf("original chat could not resume: %+v", result)
			}
		})
	}
}

func TestReleaseChatDuringUserControlAndDelayedResponse(t *testing.T) {
	s, _, control := newMCP(t, true)
	t.Setenv("GRASP_DESKTOP_RUN_DIR", s.Paths.RunDir)
	key := fmt.Sprintf("%x", sha256.Sum256([]byte("chat-id")))
	end, err := control.beginInput(key)
	if err != nil {
		t.Fatal(err)
	}
	ReleaseChat("another-id")
	if control.load().Input == nil {
		t.Fatal("unrelated chat released the desktop")
	}
	if _, err = control.Set(HolderUser, "a"); err != nil {
		t.Fatal(err)
	}
	ReleaseChat("chat-id")
	if control.Read().Holder != HolderUser {
		t.Fatal("release disturbed the viewer")
	}
	if _, err = control.Set(HolderAgent, "a"); err != nil {
		t.Fatal(err)
	}
	if _, err = control.beginInput("other"); err == nil {
		t.Fatal("concurrent input while operation is still running")
	}
	end()
	other, err := control.beginInput("other")
	if err != nil {
		t.Fatal("late completion revived a stopped chat", err)
	}
	other()
}

func TestLastViewerExpiryAndLateObservation(t *testing.T) {
	_, _, ctl := newMCP(t, true)
	now := time.Now()
	ctl.now = func() time.Time { return now }
	end, err := ctl.beginInput("a")
	if err != nil {
		t.Fatal(err)
	}
	end()
	set := func(holder, viewer string) {
		if _, err := ctl.Set(holder, viewer); err != nil {
			t.Fatal(err)
		}
	}
	set(HolderUser, "a")
	set(HolderAgent, "a")
	observed := ctl.observation("a", "")
	set(HolderUser, "b")
	set(HolderUser, "c")
	set(HolderAgent, "b")
	if ctl.Read().Holder != HolderUser {
		t.Fatal("lost the last viewer")
	}
	now = now.Add(ControlTTL)
	observed()
	if _, err := ctl.beginInput("a"); err == nil || err.Error() != i18n.T(i18n.DesktopReview) {
		t.Fatal("stale screenshot accepted", err)
	}
	now = now.Add(chatInputTTL - time.Second)
	if _, err := ctl.beginInput("b"); err == nil {
		t.Fatal("user expiry did not start a fresh interval")
	}
	now = now.Add(time.Second)
	set(HolderUser, "c")
	set(HolderAgent, "c")
	release, err := ctl.beginInput("b")
	if err != nil {
		t.Fatal("expired chat was restored", err)
	}
	release()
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
	offset.Add(int64(10 * time.Minute))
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
	offset.Add(int64(5 * time.Minute))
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
