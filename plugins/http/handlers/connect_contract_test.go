package handlers_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
)

// CONNECT must never enter a browser proxy, even for a signed-in caller.
// Verify the router's own missing-route response, including for invalid IDs.
func TestBrowserProxiesDoNotRegisterConnect(t *testing.T) {
	hn := newHarness(t)
	server := httptest.NewServer(hn.r)
	t.Cleanup(server.Close)
	client := server.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	for _, path := range []string{
		"/sandbox/532/nested", "/sandbox-bridge/532/nested",
		"/sandbox/invalid/nested", "/sandbox-bridge/invalid/nested",
		"/preview/connect/9191/nested", "/preview/connect/invalid/nested",
	} {
		for _, signedIn := range []bool{false, true} {
			req, err := http.NewRequestWithContext(t.Context(), http.MethodConnect, server.URL+path+"?q=a%2Fb", nil)
			if err != nil {
				t.Fatal(err)
			}
			if signedIn {
				req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: hn.cookie})
			}
			response, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			body, err := io.ReadAll(response.Body)
			_ = response.Body.Close()
			if err != nil || response.StatusCode != http.StatusNotFound || string(body) != "not found: "+path {
				t.Errorf("CONNECT %s signedIn=%v: %d %q (%v)", path, signedIn, response.StatusCode, body, err)
			}
		}
	}
}
