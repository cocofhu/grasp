package previewinject

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// EmbedOriginPath lets the pick script learn which Grasp origin a chat-drawer
// ticket belongs to. The ticket arrives in the page URL, so it cannot vouch
// for its own origin; the answer comes from the Grasp server configured by
// the sandbox bootstrap.
const EmbedOriginPath = "/__grasp/embed-origin"

const embedLookupTimeout = 5 * time.Second

// EmbedLookup resolves drawer tickets against Grasp. A zero value answers 404.
type EmbedLookup struct {
	// SessionURL is GRASP_ARTIFACT_URL: <grasp>/mcp/sessions/<sessionId>.
	SessionURL string
	Token      string
	// Conversation sandboxes can have artifact MCP configured only inside the agent.
	// The runtime download URL still identifies the Grasp server.
	RuntimeURL string
	Client     *http.Client
}

type embedOrigin struct {
	Origin    string `json:"origin"`
	SessionID string `json:"sessionId"`
	Kind      string `json:"kind"`
}

// endpoint is fixed by bootstrap. A shared sandbox has no session at boot,
// so its drawer uses the session bound to the one-shot ticket.
func (l EmbedLookup) endpoint() (target, token string) {
	if session, token := strings.TrimSpace(l.SessionURL), strings.TrimSpace(l.Token); session != "" && token != "" {
		return strings.TrimRight(session, "/") + "/embed-origin", token
	}
	runtime, err := url.Parse(strings.TrimSpace(l.RuntimeURL))
	if err != nil || runtime.Host == "" || (runtime.Scheme != "http" && runtime.Scheme != "https") {
		return "", ""
	}
	return runtime.Scheme + "://" + runtime.Host + "/embed-api/origin/", ""
}

func (l EmbedLookup) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	ticket := strings.TrimSpace(r.URL.Query().Get("ticket"))
	sessionID := strings.TrimSpace(r.URL.Query().Get("sessionId"))
	if ticket == "" || sessionID == "" || sessionID == "." || sessionID == ".." || strings.ContainsAny(sessionID, "/\\") {
		http.NotFound(w, r)
		return
	}
	got, ok := l.lookup(r, ticket, sessionID)
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(got)
}

func (l EmbedLookup) lookup(r *http.Request, ticket, sessionID string) (embedOrigin, bool) {
	target, token := l.endpoint()
	if target == "" {
		return embedOrigin{}, false
	}
	// Parse only the bootstrap endpoint. The page supplies one path segment
	// and a query value, never the request authority.
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, target, nil)
	if err != nil {
		return embedOrigin{}, false
	}
	req.URL.RawQuery = url.Values{"ticket": {ticket}}.Encode()
	if token == "" {
		req.URL.Path += sessionID
	} else {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	client := http.Client{Timeout: embedLookupTimeout}
	if l.Client != nil {
		client = *l.Client
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return embedOrigin{}, false
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return embedOrigin{}, false
	}
	var got embedOrigin
	if json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&got) != nil {
		return embedOrigin{}, false
	}
	if got.Kind != "conversation" || got.SessionID != sessionID || !validOrigin(got.Origin) {
		return embedOrigin{}, false
	}
	return got, true
}

func validOrigin(s string) bool {
	u, err := url.Parse(s)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	return u.Path == "" && u.RawQuery == "" && u.Fragment == "" && u.User == nil
}
