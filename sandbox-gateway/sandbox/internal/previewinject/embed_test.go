package previewinject

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func embedProxy(t *testing.T, grasp http.HandlerFunc, token string) *httptest.Server {
	t.Helper()
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("app"))
	}))
	t.Cleanup(up.Close)
	g := httptest.NewServer(grasp)
	t.Cleanup(g.Close)
	u, _ := url.Parse(up.URL)
	p := httptest.NewServer(NewHandlerWithEmbed(u, scriptURL, EmbedLookup{SessionURL: g.URL + "/mcp/sessions/chat-a", Token: token}))
	t.Cleanup(p.Close)
	return p
}

func getEmbed(t *testing.T, base, query string) (int, embedOrigin) {
	t.Helper()
	resp, err := http.Get(base + EmbedOriginPath + query)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var got embedOrigin
	if resp.StatusCode == http.StatusOK {
		if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
	}
	return resp.StatusCode, got
}

func TestEmbedOriginAsksGraspWithSessionToken(t *testing.T) {
	var seen *http.Request
	p := embedProxy(t, func(w http.ResponseWriter, r *http.Request) {
		seen = r
		if r.Header.Get("Authorization") != "Bearer session-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(embedOrigin{Origin: "https://grasp.example", SessionID: "chat-a", Kind: "conversation"})
	}, "session-token")

	code, got := getEmbed(t, p.URL, "?ticket=tk&sessionId=chat-a")
	if code != http.StatusOK || got.Origin != "https://grasp.example" || got.SessionID != "chat-a" {
		t.Fatalf("code=%d got=%+v", code, got)
	}
	if seen.URL.Path != "/mcp/sessions/chat-a/embed-origin" || seen.URL.Query().Get("ticket") != "tk" {
		t.Fatalf("upstream request %s", seen.URL)
	}
}

func TestEmbedOriginRejects(t *testing.T) {
	origin := "https://grasp.example"
	sessionID := "chat-a"
	status := http.StatusOK
	p := embedProxy(t, func(w http.ResponseWriter, _ *http.Request) {
		if status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		_ = json.NewEncoder(w).Encode(embedOrigin{Origin: origin, SessionID: sessionID, Kind: "conversation"})
	}, "session-token")

	if code, _ := getEmbed(t, p.URL, "?sessionId=chat-a"); code != http.StatusNotFound {
		t.Fatalf("missing ticket: %d", code)
	}
	status = http.StatusNotFound
	if code, _ := getEmbed(t, p.URL, "?ticket=tk&sessionId=chat-a"); code != http.StatusNotFound {
		t.Fatalf("grasp 404: %d", code)
	}
	status = http.StatusOK
	sessionID = "other"
	if code, _ := getEmbed(t, p.URL, "?ticket=tk&sessionId=chat-a"); code != http.StatusNotFound {
		t.Fatalf("session mismatch: %d", code)
	}
	sessionID = "chat-a"
	for _, bad := range []string{"javascript:alert(1)", "https://grasp.example/path", "grasp.example", ""} {
		origin = bad
		if code, _ := getEmbed(t, p.URL, "?ticket=tk&sessionId=chat-a"); code != http.StatusNotFound {
			t.Fatalf("origin %q: %d", bad, code)
		}
	}
}

func TestEmbedOriginWithoutSessionCredentials(t *testing.T) {
	called := false
	p := embedProxy(t, func(http.ResponseWriter, *http.Request) { called = true }, "")
	if code, _ := getEmbed(t, p.URL, "?ticket=tk&sessionId=chat-a"); code != http.StatusNotFound || called {
		t.Fatalf("code=%d called=%v", code, called)
	}
}

func TestEmbedOriginUsesSharedRuntimeServer(t *testing.T) {
	grasp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("ticket")
		if (id != "chat-a" && id != "chat-b") || r.URL.Path != "/embed-api/origin/"+id || r.Header.Get("Authorization") != "" {
			t.Errorf("unexpected origin lookup: %s", r.URL)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(embedOrigin{Origin: "https://grasp.example", SessionID: id, Kind: "conversation"})
	}))
	defer grasp.Close()
	lookup := EmbedLookup{RuntimeURL: grasp.URL + "/sandbox-inject/bootstrap.tgz"}
	injector := httptest.NewServer(http.HandlerFunc(lookup.serve))
	defer injector.Close()
	for _, id := range []string{"chat-a", "chat-b"} {
		code, got := getEmbed(t, injector.URL, "?ticket="+id+"&sessionId="+id)
		if code != http.StatusOK || got.SessionID != id || got.Kind != "conversation" || got.Origin != "https://grasp.example" {
			t.Fatalf("runtime origin: code=%d got=%+v", code, got)
		}
	}
	for _, invalid := range []string{"", ".", "..", "not/a/session"} {
		if code, _ := getEmbed(t, injector.URL, "?ticket=chat-a&sessionId="+url.QueryEscape(invalid)); code != http.StatusNotFound {
			t.Fatalf("invalid session %q: %d", invalid, code)
		}
	}
}

func TestSessionFrameSource(t *testing.T) {
	if frame := (EmbedLookup{SessionURL: "https://grasp.example/mcp/sessions/chat-a", Token: "token"}).frameSource(); frame != "http://*:*/embed/sessions/chat-a/" {
		t.Fatalf("session frame path = %q", frame)
	}
}

func TestEmbedOriginUsesOnlyConfiguredServer(t *testing.T) {
	const ticket = "a+b & c"
	grasp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/embed-api/origin/chat-a" || r.URL.Query().Get("ticket") != ticket {
			t.Errorf("unexpected lookup %s", r.URL)
			return
		}
		http.Redirect(w, r, "/elsewhere", http.StatusFound)
	}))
	defer grasp.Close()
	client := grasp.Client()
	lookup := EmbedLookup{RuntimeURL: grasp.URL, Client: client}
	injector := httptest.NewServer(http.HandlerFunc(lookup.serve))
	defer injector.Close()

	code, _ := getEmbed(t, injector.URL, "?ticket="+url.QueryEscape(ticket)+"&sessionId=chat-a")
	if code != http.StatusNotFound || client.CheckRedirect != nil {
		t.Fatalf("expected a rejected redirect and an unchanged shared client, got status %d", code)
	}
}
