package handlers

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/plugins/http/mount"
)

func htmlResponse(body string) *http.Response {
	resp := &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
	resp.Header.Set("Content-Type", "text/html; charset=utf-8")
	return resp
}

func TestPreviewModifyResponse_RewritesHTML(t *testing.T) {
	const prefix = "/preview/run-1/9090/"
	body := `<!doctype html><html><head><meta charset="utf-8"></head><body>` +
		`<script src="/assets/app.js"></script>` +
		`<link href="/style.css" rel="stylesheet">` +
		`<a href="/foo">x</a>` +
		`<img src="rel.png">` +
		`<img src="//cdn.example.com/a.png">` +
		`<a href="https://ex.com/y">e</a>` +
		`</body></html>`

	resp := htmlResponse(body)
	if err := rewritePreviewResponse(prefix, "")(resp); err != nil {
		t.Fatalf("modify: %v", err)
	}
	out, _ := io.ReadAll(resp.Body)
	got := string(out)

	// <base> injected right after <head>, exactly once.
	if !strings.Contains(got, `<head><base href="`+prefix+`">`) {
		t.Fatalf("base tag not injected after <head>: %s", got)
	}
	if strings.Count(got, "<base ") != 1 {
		t.Fatalf("expected exactly one <base>, got %d: %s", strings.Count(got, "<base "), got)
	}

	// Root-absolute attributes re-anchored under the prefix.
	if !strings.Contains(got, `<script src="`+prefix+`assets/app.js">`) {
		t.Fatalf("script src not rewritten: %s", got)
	}
	if !strings.Contains(got, `<link href="`+prefix+`style.css"`) {
		t.Fatalf("link href not rewritten: %s", got)
	}
	if !strings.Contains(got, `<a href="`+prefix+`foo">`) {
		t.Fatalf("anchor href not rewritten: %s", got)
	}

	// Relative, protocol-relative and absolute URLs are left untouched.
	if !strings.Contains(got, `<img src="rel.png">`) {
		t.Fatalf("relative src should be untouched: %s", got)
	}
	if !strings.Contains(got, `<img src="//cdn.example.com/a.png">`) {
		t.Fatalf("protocol-relative src should be untouched: %s", got)
	}
	if !strings.Contains(got, `<a href="https://ex.com/y">`) {
		t.Fatalf("absolute href should be untouched: %s", got)
	}

	// Content-Length reflects the rewritten body.
	if resp.Header.Get("Content-Length") == "" {
		t.Fatalf("Content-Length not set")
	}
}

func TestPreviewModifyResponse_PreservesNestedDocumentBase(t *testing.T) {
	const prefix = "/preview/run-1/9090/"
	for _, entry := range []string{"/shop/a%2Fb/list?tag=x&tag=y", "/?tag=x"} {
		resp := htmlResponse(`<head></head><img src="item.png"><a href="/cart">Cart</a>`)
		resp.Request = httptest.NewRequest(http.MethodGet, entry, nil)
		if err := rewritePreviewResponse(prefix, "")(resp); err != nil {
			t.Fatal(err)
		}
		out, _ := io.ReadAll(resp.Body)
		got := string(out)
		if strings.Contains(got, "<base ") || !strings.Contains(got, `src="item.png"`) || !strings.Contains(got, `href="`+prefix+`cart"`) {
			t.Fatalf("unexpected asset paths for %s: %s", entry, got)
		}
	}
}

func TestPreviewModifyResponse_RewritesLocation(t *testing.T) {
	const prefix = "/preview/run-1/9090/"

	resp := &http.Response{StatusCode: http.StatusFound, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(""))}
	resp.Header.Set("Location", "/dashboard")
	if err := rewritePreviewResponse(prefix, "")(resp); err != nil {
		t.Fatalf("modify: %v", err)
	}
	if got := resp.Header.Get("Location"); got != prefix+"dashboard" {
		t.Fatalf("root-absolute Location not rewritten: %q", got)
	}

	resp2 := &http.Response{StatusCode: http.StatusFound, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(""))}
	resp2.Header.Set("Location", "https://example.com/x")
	if err := rewritePreviewResponse(prefix, "")(resp2); err != nil {
		t.Fatalf("modify: %v", err)
	}
	if got := resp2.Header.Get("Location"); got != "https://example.com/x" {
		t.Fatalf("absolute Location should be untouched: %q", got)
	}
}

func TestPreviewModifyResponse_SkipsNonHTMLAndUpgrade(t *testing.T) {
	const prefix = "/preview/run-1/9090/"

	// Non-HTML body must be passed through byte-for-byte.
	js := `import "/assets/x.js"; fetch("/api")`
	resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(js))}
	resp.Header.Set("Content-Type", "application/javascript")
	if err := rewritePreviewResponse(prefix, "")(resp); err != nil {
		t.Fatalf("modify: %v", err)
	}
	out, _ := io.ReadAll(resp.Body)
	if string(out) != js {
		t.Fatalf("JS body must be untouched, got: %s", out)
	}

	// Protocol switch (WebSocket upgrade) must be a no-op.
	up := &http.Response{StatusCode: http.StatusSwitchingProtocols, Header: http.Header{}}
	up.Header.Set("Content-Type", "text/html")
	if err := rewritePreviewResponse(prefix, "")(up); err != nil {
		t.Fatalf("modify upgrade: %v", err)
	}
}

func TestIsRootAbsolute(t *testing.T) {
	cases := map[string]bool{
		"/foo":             true,
		"/":                true,
		"//cdn/x":          false,
		"http://ex.com":    false,
		"https://ex.com/y": false,
		"relative/path":    false,
		"":                 false,
	}
	for in, want := range cases {
		if got := isRootAbsolute(in); got != want {
			t.Fatalf("isRootAbsolute(%q)=%v want %v", in, got, want)
		}
	}
}

func TestServerPreviewHarness(t *testing.T) {
	const tag = `<script defer src="/preview-pick.js"></script>`
	for _, enabled := range []bool{false, true} {
		h := &Handlers{}
		if enabled {
			h.PageHarness = &mount.PageHarness{Head: func(bool) string { return tag }}
		}
		r := htmlResponse(`<html><head></head><body><img src="/app.png"></body></html>`)
		if err := h.previewRewriter("/preview/s/3000/")(r); err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(r.Body)
		if err != nil || strings.Contains(string(data), tag) != enabled || !strings.Contains(string(data), `src="/preview/s/3000/app.png"`) {
			t.Fatal("unexpected preview markup", err)
		}
		r = htmlResponse("app()")
		r.Header.Set("Content-Type", "application/javascript")
		if err := h.previewRewriter("/preview/s/3000/")(r); err != nil {
			t.Fatal(err)
		}
		data, err = io.ReadAll(r.Body)
		if err != nil || string(data) != "app()" {
			t.Fatal("asset modified")
		}
	}
}

func TestProjectPreviewKeepsExternalScriptsAnonymous(t *testing.T) {
	const prefix = "/preview/conversation-team-demo/3000/"
	doc := `<html><head><link rel="modulepreload" href="/lib.js"><script type="module" crossorigin src="/entry.js"></script><script type="module" src="https://cdn.example.org/foo.js"></script></head><body></body></html>`
	resp := htmlResponse(doc)
	if err := rewritePreviewResponse(prefix, "")(resp); err != nil {
		t.Fatal(err)
	}
	out, _ := io.ReadAll(resp.Body)
	got := string(out)
	if !strings.Contains(got, projectFetchShim) || strings.Count(got, `crossorigin="use-credentials"`) != 2 || !strings.Contains(got, `src="`+prefix+`entry.js"`) ||
		!strings.Contains(got, `<script type="module" src="https://cdn.example.org/foo.js">`) {
		t.Fatal(got)
	}
	base := `<base href="https://cdn.example.org/">` + doc
	if projectAssetHTML(base, prefix) != base {
		t.Fatal("rewrote a document with an external base")
	}
}
