package handlers_test

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/sandboxgw/sandboxtest"

	auth "github.com/cocofhu/grasp/internal/identity/httpapi"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
)

func TestSandboxConnectContract(t *testing.T) {
	hn := newHarness(t)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Transport-Method", r.Method)
		w.Header().Set("X-Transport-URI", r.URL.RequestURI())
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, "upstream fixture\n")
	}))
	t.Cleanup(upstream.Close)
	address := upstream.Listener.Addr().String()
	_, portText, err := net.SplitHostPort(address)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}
	const name = "m4-transport-proxy"
	hn.fg.Seed(name)
	hn.fg.SetEndpoints(name, map[string]string{"ide": address, "session": address})
	seedM4HTTPRows(t, hn, &models.Sandbox{
		ID: 532, ProjectID: new("project-532"), ProjectOwner: "admin", Name: sandboxtest.LocalID(name),
		Status: models.SandboxStatusRunning, CodeServerPort: port, ACPPort: port,
	})
	server := httptest.NewServer(hn.r)
	t.Cleanup(server.Close)
	client := server.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	const suffix = "/nested/resource?q=a%2Fb"
	for _, prefix := range []string{"/sandbox/532", "/sandbox-bridge/532"} {
		req, err := http.NewRequestWithContext(ctx, http.MethodConnect, server.URL+prefix+suffix, nil)
		if err != nil {
			t.Fatal(err)
		}
		response, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()
		if location := response.Header.Get("Location"); response.StatusCode != http.StatusFound || location != "/login?redirect="+url.QueryEscape(prefix+suffix) {
			t.Fatalf("anonymous sandbox proxy: status=%d location=%q", response.StatusCode, location)
		}

		req, err = http.NewRequestWithContext(ctx, http.MethodConnect, server.URL+prefix+suffix, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: hn.cookie})
		response, err = client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(response.Body)
		_ = response.Body.Close()
		if err != nil || response.StatusCode != http.StatusBadGateway ||
			response.Header.Get("X-Transport-Method") != "" ||
			!strings.HasPrefix(response.Header.Get("Content-Type"), "text/html") ||
			!strings.Contains(string(body), "client sent unsupported CONNECT request") {
			t.Fatalf("CONNECT %s: %d %v %s", prefix, response.StatusCode, response.Header, body)
		}
		t.Logf("CONNECT sandbox %s authenticated=%d anonymous=302 upstream=unsent content=%q", prefix, response.StatusCode, response.Header.Get("Content-Type"))
	}
}

func TestMountedPreviewConnectContract(t *testing.T) {
	hn := newHarness(t)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("CONNECT reached the stock proxy upstream: %s", r.Method)
		w.WriteHeader(http.StatusAccepted)
	}))
	t.Cleanup(upstream.Close)
	preview := newPreviewFixture(hn.db, nil)
	hn.h.Preview = preview
	hn.host.SetPreviewStore(preview)
	if err := preview.ReplacePreview(mcp.PreviewPort{
		SessionID: "connect", Port: 9191, Label: "preview", Host: upstream.URL,
		Healthy: true, RegisteredAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(hn.r)
	t.Cleanup(server.Close)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	for suffix, expected := range map[string]int{
		"/9191/nested":    http.StatusBadGateway,
		"/invalid/nested": http.StatusBadRequest,
		"/9192/nested":    http.StatusNotFound,
	} {
		req, err := http.NewRequestWithContext(ctx, http.MethodConnect, server.URL+"/preview/connect"+suffix, nil)
		if err != nil {
			t.Fatal(err)
		}
		response, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(response.Body)
		_ = response.Body.Close()
		if err != nil || response.StatusCode != expected || !strings.HasPrefix(response.Header.Get("Content-Type"), "text/plain") {
			t.Fatalf("preview %s CONNECT: %d %v %q (%v)", suffix, response.StatusCode, response.Header, body, err)
		}
		if expected == http.StatusBadGateway && string(body) != "preview upstream unreachable" {
			t.Fatalf("preview CONNECT body: %q", body)
		}
		t.Logf("CONNECT preview %s status=%d type=%q body=%q", suffix, response.StatusCode, response.Header.Get("Content-Type"), body)
	}
}
