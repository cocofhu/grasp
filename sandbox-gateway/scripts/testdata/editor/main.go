// The isolated Runner launches this editor fixture on a private Unix socket.
// A WebSocket edit is visible to both HTTP and the guest's SSH PTY.
package main

import (
	"net"
	"net/http"
	"os"

	"github.com/gorilla/websocket"
)

func main() {
	if len(os.Args) < 3 || os.Args[1] != "--socket" {
		panic("missing editor socket")
	}
	ln, err := net.Listen("unix", os.Args[2])
	if err != nil {
		panic(err)
	}
	if err := http.Serve(ln, http.HandlerFunc(editor)); err != nil {
		panic(err)
	}
}

func editor(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "" || r.Header.Get("Grasp-Binding") != "" || r.Header.Get("Grasp-Service") != "" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if r.URL.Path == "/login" && r.Method == http.MethodPost && r.FormValue("password") == "project-token" {
		http.SetCookie(w, &http.Cookie{Name: "key", Value: "editor", Path: "/"})
		w.WriteHeader(http.StatusFound)
		return
	}
	if key, err := r.Cookie("key"); err != nil || key.Value != "editor" || r.URL.Path != "/marker" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if !websocket.IsWebSocketUpgrade(r) {
		b, err := os.ReadFile("/run/workspace")
		if err != nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write(b)
		return
	}
	ws, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer func() { _ = ws.Close() }()
	for {
		kind, b, err := ws.ReadMessage()
		if err != nil {
			return
		}
		if len(b) > 0 {
			if err := os.WriteFile("/run/workspace", b, 0600); err != nil {
				return
			}
		}
		data, err := os.ReadFile("/run/workspace")
		if err != nil || ws.WriteMessage(kind, data) != nil {
			return
		}
	}
}
