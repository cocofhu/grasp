package handlers

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
)

func testIDEDialer(server *httptest.Server) func(context.Context) (net.Conn, error) {
	return func(ctx context.Context) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", server.Listener.Addr().String())
	}
}

func newTestGinContext(path string) (*gin.Context, *httptest.ResponseRecorder) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	req := httptest.NewRequest(http.MethodGet, path, nil)
	c.Request = req
	return c, w
}

func TestAutoLoginCodeServerWritesMountedCookie(t *testing.T) {
	gin.SetMode(gin.TestMode)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/login" {
			t.Fatalf("login path = %q, want /login", r.URL.Path)
		}
		if err := r.ParseForm(); err != nil {
			t.Fatalf("ParseForm() error = %v", err)
		}
		if got := r.Form.Get("password"); got != "secret" {
			t.Fatalf("password = %q, want secret", got)
		}
		http.SetCookie(w, &http.Cookie{Name: "key", Value: "abc", Path: "/"})
		w.WriteHeader(http.StatusFound)
	}))
	defer upstream.Close()

	c, w := newTestGinContext("/sandbox/42/")
	c.Request.AddCookie(&http.Cookie{Name: auth.CookieName, Value: "jwt"})

	if err := autoLoginCodeServer(c, 42, testIDEDialer(upstream), "secret"); err != nil {
		t.Fatalf("autoLoginCodeServer() error = %v", err)
	}
	setCookies := w.Result().Cookies()
	if len(setCookies) != 1 {
		t.Fatalf("Set-Cookie count = %d, want 1", len(setCookies))
	}
	if setCookies[0].Name != "key" || setCookies[0].Value != "abc" || setCookies[0].Path != "/sandbox/42/" {
		t.Fatalf("mounted cookie = %#v", setCookies[0])
	}
	if got := c.Request.Header.Get("Cookie"); !strings.Contains(got, "key=abc") {
		t.Fatalf("request Cookie = %q, want key=abc", got)
	}
}

func TestAutoLoginSkipsWhenUpstreamCookieExists(t *testing.T) {
	called := false
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer upstream.Close()

	c, _ := newTestGinContext("/sandbox/42/")
	c.Request.AddCookie(&http.Cookie{Name: "key", Value: "abc"})

	if err := autoLoginCodeServer(c, 42, testIDEDialer(upstream), "secret"); err != nil {
		t.Fatalf("autoLoginCodeServer() error = %v", err)
	}
	if called {
		t.Fatal("autoLoginCodeServer() called upstream despite existing upstream cookie")
	}
}

func TestAutoLoginSkipsEmptyPassword(t *testing.T) {
	called := false
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()

	c, _ := newTestGinContext("/sandbox/1/")
	if err := autoLoginCodeServer(c, 1, testIDEDialer(upstream), ""); err != nil {
		t.Fatalf("autoLoginCodeServer() error = %v", err)
	}
	if called {
		t.Fatal("autoLoginCodeServer() should no-op when password is empty")
	}
}

func TestMergeUpstreamQueryAddsDefaultFolder(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "http://upstream/", nil)
	mergeUpstreamQuery(req, url.Values{})
	if got := req.URL.Query().Get("folder"); got != DefaultCodeServerWorkspaceFolder {
		t.Fatalf("folder = %q, want %q", got, DefaultCodeServerWorkspaceFolder)
	}
}

func TestIDETransportLimitsDialToRequest(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	called := make(chan struct{})
	transport := ideTransport(ctx, func(dial context.Context) (net.Conn, error) {
		close(called)
		<-dial.Done()
		return nil, dial.Err()
	})
	if transport.Proxy != nil || !transport.DisableKeepAlives {
		t.Fatal("editor can reuse an unrelated connection")
	}
	for _, addr := range []string{"localhost:80", "other.invalid:80", ideHost + ":22"} {
		if _, err := transport.DialContext(t.Context(), "tcp", addr); err == nil {
			t.Fatal("arbitrary target", addr)
		}
	}
	done := make(chan error, 1)
	go func() {
		_, err := transport.DialContext(t.Context(), "tcp", ideHost+":80")
		done <- err
	}()
	select {
	case <-called:
		cancel()
	case <-time.After(3 * time.Second):
		t.Fatal("missing IDE dial")
	}
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal("lost browser cancellation", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("browser left a pending upgrade")
	}
}
