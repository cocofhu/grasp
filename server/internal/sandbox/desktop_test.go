package sandbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func desktopBridge(t *testing.T, handler http.HandlerFunc) (string, int) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/login" {
			http.SetCookie(w, &http.Cookie{Name: "agentchat_session", Value: "c", Path: "/"})
			_, _ = w.Write([]byte(`{"ok":true}`))
			return
		}
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	return splitTestHost(t, srv.URL)
}

func TestDesktopClipboardReusesBridgeSession(t *testing.T) {
	var logins, writes atomic.Int32
	var expire atomic.Bool
	var connections atomic.Int32
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/login" {
			http.SetCookie(w, &http.Cookie{Name: acpSessionCookieName, Value: fmt.Sprint(logins.Add(1))})
			return
		}
		cookie, err := r.Cookie(acpSessionCookieName)
		if expire.Swap(false) || err != nil || cookie.Value != fmt.Sprint(logins.Load()) {
			http.Error(w, "expired", http.StatusUnauthorized)
			return
		}
		if r.Method == http.MethodPut {
			var input struct{ Text string }
			if r.URL.Query().Get("state") != "1" || json.NewDecoder(r.Body).Decode(&input) != nil || input.Text != "next" {
				t.Errorf("bad clipboard write")
			}
			writes.Add(1)
		}
		_, _ = io.WriteString(w, `{"generation":"x11","revision":8,"owned":true}`)
	}))
	srv.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			connections.Add(1)
		}
	}
	srv.Start()
	defer srv.Close()
	host, port := splitTestHost(t, srv.URL)
	var session BridgeSession
	first, err := session.GetDesktopClipboardState(t.Context(), host, port, "pw", DesktopClipboardState{})
	if err != nil || !first.Owned {
		t.Fatalf("initial read = %+v, %v", first, err)
	}
	write := func(password string) {
		t.Helper()
		if state, err := session.SetDesktopClipboard(t.Context(), host, port, password, "next"); err != nil || state != first {
			t.Fatalf("write = %+v, %v", state, err)
		}
	}
	write("pw")
	if logins.Load() != 1 || connections.Load() != 1 {
		t.Fatalf("reads and writes used %d logins and %d connections", logins.Load(), connections.Load())
	}
	expire.Store(true)
	write("pw")
	write("rotated password")
	if logins.Load() != 3 || writes.Load() != 3 {
		t.Fatalf("expiry and rotation: logins=%d writes=%d", logins.Load(), writes.Load())
	}
	otherHost, otherPort := desktopBridge(t, func(w http.ResponseWriter, r *http.Request) {
		if cookie, err := r.Cookie(acpSessionCookieName); err != nil || cookie.Value != "c" {
			t.Error("clipboard reused a login from a different bridge")
		}
		_, _ = io.WriteString(w, `{"generation":"other","revision":0,"owned":false}`)
	})
	if state, err := session.GetDesktopClipboardState(t.Context(), otherHost, otherPort, "rotated password", first); err != nil || state.Generation != "other" {
		t.Fatalf("new bridge: %+v, %v", state, err)
	}
}

func TestDesktopClipboardLegacyWriteWaitsForOwnership(t *testing.T) {
	host, port := desktopBridge(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPut:
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Query().Get("after") == "":
			_, _ = io.WriteString(w, `{"generation":"x11","revision":7,"owned":true}`)
		case r.URL.Query().Get("after") == "x11:7":
			_, _ = io.WriteString(w, `{"generation":"x11","revision":8,"owned":true}`)
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
			http.Error(w, "invalid baseline", http.StatusBadRequest)
		}
	})
	var session BridgeSession
	got, err := session.SetDesktopClipboard(t.Context(), host, port, "pw", "first local text")
	if err != nil || got != (DesktopClipboardState{Generation: "x11", Revision: 8, Owned: true}) {
		t.Fatalf("legacy write: %+v, %v", got, err)
	}
}

func TestDesktopClipboardLegacyWriteAcceptsTextWithoutState(t *testing.T) {
	for _, failRead := range []int32{1, 2} {
		t.Run(fmt.Sprintf("GET %d fails", failRead), func(t *testing.T) {
			var reads, writes atomic.Int32
			host, port := desktopBridge(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPut {
					writes.Add(1)
					w.WriteHeader(http.StatusNoContent)
					return
				}
				if reads.Add(1) == failRead {
					http.Error(w, "state unavailable", http.StatusServiceUnavailable)
					return
				}
				_, _ = io.WriteString(w, `{"generation":"x11","revision":7,"owned":true}`)
			})
			var session BridgeSession
			state, err := session.SetDesktopClipboard(t.Context(), host, port, "pw", "local text")
			if err != nil || state != (DesktopClipboardState{}) || writes.Load() != 1 || reads.Load() != failRead {
				t.Fatalf("legacy write: state=%+v err=%v writes=%d reads=%d", state, err, writes.Load(), reads.Load())
			}
		})
	}
}

func TestDesktopStatusAndControl(t *testing.T) {
	var got map[string]string
	host, port := desktopBridge(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/desktop/status" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"mode":"desktop","shellReady":true,"agentActive":true,"holder":"agent","apps":["blender"]}`))
		case r.URL.Path == "/api/desktop/control" && r.Method == http.MethodPut:
			_ = json.NewDecoder(r.Body).Decode(&got)
			_, _ = w.Write([]byte(`{"mode":"desktop","holder":"user","expiresAt":"x","apps":[]}`))
		default:
			http.NotFound(w, r)
		}
	})
	st, err := GetDesktopStatus(context.Background(), host, port, "pw")
	if err != nil || st.Mode != "desktop" || !st.AgentActive || len(st.Apps) != 1 {
		t.Fatalf("status %+v %v", st, err)
	}
	st, err = SetDesktopControl(context.Background(), host, port, "pw", "user", "alice:tab")
	if err != nil || st.Holder != "user" {
		t.Fatalf("control %+v %v", st, err)
	}
	if got["holder"] != "user" || got["client"] != "alice:tab" {
		t.Fatalf("body %+v", got)
	}
}

func TestDesktopStatusOldBundleIsBrowser(t *testing.T) {
	host, port := desktopBridge(t, http.NotFound)
	st, err := GetDesktopStatus(context.Background(), host, port, "pw")
	if err != nil || st.Mode != "browser" || st.Holder != "agent" || st.Apps == nil {
		t.Fatalf("status %+v %v", st, err)
	}
	_, err = SetDesktopControl(context.Background(), host, port, "pw", "user", "c")
	var he *ChatHTTPError
	if !errors.As(err, &he) || he.StatusCode != http.StatusNotFound {
		t.Fatalf("control err %v", err)
	}
}

func TestDesktopErrors(t *testing.T) {
	host, port := desktopBridge(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/desktop/control" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`{not json`))
	})
	if _, err := GetDesktopStatus(context.Background(), host, port, "pw"); err == nil {
		t.Fatal("bad json accepted")
	}
	_, err := SetDesktopControl(context.Background(), host, port, "pw", "bad", "c")
	var he *ChatHTTPError
	if !errors.As(err, &he) || he.StatusCode != http.StatusBadRequest {
		t.Fatalf("control err %v", err)
	}
	if _, err := GetDesktopStatus(context.Background(), "127.0.0.1", 1, "pw"); err == nil {
		t.Fatal("unreachable accepted")
	}
	if _, err := SetDesktopControl(context.Background(), "127.0.0.1", 1, "pw", "user", "c"); err == nil {
		t.Fatal("unreachable accepted")
	}
}
