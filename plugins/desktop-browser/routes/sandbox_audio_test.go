package routes

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func mediaSockets(t *testing.T) (*websocket.Conn, *websocket.Conn) {
	t.Helper()
	conns := make(chan *websocket.Conn, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := upgrader.Upgrade(w, r, nil)
		if err == nil {
			conns <- c
		}
	}))
	defer srv.Close()
	client, _, err := websocket.DefaultDialer.DialContext(t.Context(), "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	server := <-conns
	t.Cleanup(func() { _ = client.Close(); _ = server.Close() })
	return client, server
}

func mediaFrame(t *testing.T, conn *websocket.Conn, kind int, want string) {
	t.Helper()
	if err := conn.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	got, data, err := conn.ReadMessage()
	if err != nil || got != kind || strings.TrimSuffix(string(data), "\n") != want {
		t.Fatalf("want type=%d %q got type=%d %q err=%v", kind, want, got, data, err)
	}
}

func TestDesktopAudioRelay(t *testing.T) {
	for _, exit := range []string{"mute", "leave", "eof"} {
		t.Run(exit, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			view, browser := mediaSockets(t)
			up, source := mediaSockets(t)
			out := &desktopOutput{conn: browser}
			control := desktopAudioControl(ctx, "screen", out, func(context.Context) (*websocket.Conn, error) {
				return up, nil
			})
			toggle := vncClientMsg{Type: previewClientMessageAudio, Viewer: "screen", ID: 1, On: true}
			control(toggle)
			mediaFrame(t, view, websocket.TextMessage, `{"id":1,"on":true,"type":"audio","viewer":"screen"}`)
			control(vncClientMsg{Type: previewClientMessageAudio, Viewer: "old", ID: toggle.ID, On: false})
			mediaFrame(t, view, websocket.TextMessage, `{"id":1,"on":false,"type":"audio","viewer":"old"}`)
			if err := source.WriteMessage(websocket.TextMessage, []byte("ignored")); err != nil {
				t.Fatal(err)
			}
			if err := source.WriteMessage(websocket.BinaryMessage, []byte{1, 2, 3, 4}); err != nil {
				t.Fatal(err)
			}
			mediaFrame(t, view, websocket.BinaryMessage, "\x02\x01\x02\x03\x04")
			switch exit {
			case "leave":
				cancel()
			case "mute":
				toggle.On = false
				control(toggle)
			case "eof":
				_ = source.Close()
			}
			if exit != "leave" {
				mediaFrame(t, view, websocket.TextMessage, `{"id":1,"on":false,"type":"audio","viewer":"screen"}`)
				if err := out.screen([]byte("RFB")); err != nil {
					t.Fatal(err)
				}
				mediaFrame(t, view, websocket.BinaryMessage, "\x01RFB")
			}
			if exit != "eof" {
				assertSoundReleased(t, source)
			}
		})
	}
}

func assertSoundReleased(t *testing.T, source *websocket.Conn) {
	t.Helper()
	if err := source.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := source.ReadMessage(); !websocket.IsCloseError(err, websocket.CloseAbnormalClosure) {
		t.Fatalf("expected upstream close, got %v", err)
	}
}

func TestDesktopAudioHandshakeDoesNotStallScreen(t *testing.T) {
	view, browser := mediaSockets(t)
	out := &desktopOutput{conn: browser}
	started, stopped := make(chan struct{}), make(chan struct{})
	first := true
	control := desktopAudioControl(t.Context(), "screen", out, func(ctx context.Context) (*websocket.Conn, error) {
		if first {
			first = false
			close(started)
			<-ctx.Done()
			close(stopped)
		}
		return nil, errors.New("no sound on this desktop")
	})
	toggle := vncClientMsg{Type: previewClientMessageAudio, Viewer: "screen", ID: 1, On: true}
	control(toggle)
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("no audio attempt")
	}
	if err := out.screen([]byte("video")); err != nil {
		t.Fatal(err)
	}
	mediaFrame(t, view, websocket.BinaryMessage, "\x01video")
	toggle.On = false
	control(toggle)
	select {
	case <-stopped:
	case <-time.After(3 * time.Second):
		t.Fatal("mute did not interrupt pending handshake")
	}
	mediaFrame(t, view, websocket.TextMessage, `{"id":1,"on":false,"type":"audio","viewer":"screen"}`)
	toggle.ID, toggle.On = 2, true
	control(toggle)
	mediaFrame(t, view, websocket.TextMessage, `{"id":2,"on":false,"type":"audio","viewer":"screen"}`)
}

func TestDesktopBusyWriterDropsPCMOnly(t *testing.T) {
	view, browser := mediaSockets(t)
	out := &desktopOutput{conn: browser}
	out.mu.Lock()
	err := out.sound([]byte("discard"))
	out.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if err := out.screen([]byte("keep")); err != nil {
		t.Fatal(err)
	}
	mediaFrame(t, view, websocket.BinaryMessage, "\x01keep")
}
