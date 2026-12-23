package previewrouting

import (
	"bytes"
	"crypto/rand"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// InjectPicker adds the same-origin picker only to complete HTML documents.
// origin is the validated public ticket origin, never a forwarded request header.
func InjectPicker(resp *http.Response, origin, platform, session string, webEnabled bool) error {
	if resp.StatusCode < http.StatusOK || resp.StatusCode == http.StatusNoContent ||
		resp.StatusCode == http.StatusPartialContent || resp.StatusCode == http.StatusNotModified ||
		resp.Request != nil && resp.Request.Method == http.MethodHead {
		return nil
	}
	if !strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "text/html") {
		return nil
	}

	if encoding := resp.Header.Get("Content-Encoding"); encoding != "" && !strings.EqualFold(encoding, "identity") {
		return nil
	}
	policies := resp.Header.Values(cspHeader)
	for _, value := range policies {
		for policy := range strings.SplitSeq(value, ",") {
			if cspBlocksInjection(policy, true) {
				return nil
			}
		}
	}

	// Keep streaming large and indefinite responses without allocating their full body.
	const limit = 8 << 20
	if resp.ContentLength > limit || strings.EqualFold(resp.Header.Get("X-Accel-Buffering"), "no") {
		return nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return err
	}
	if len(body) > limit {
		resp.Body = struct {
			io.Reader
			io.Closer
		}{io.MultiReader(bytes.NewReader(body), resp.Body), resp.Body}
		return nil
	}
	_ = resp.Body.Close()
	var nonce string
	page := scanHTML(body, origin)
	for _, meta := range page.policies {
		policy := meta.token.Attr[attribute(meta.token, "content")].Val
		if cspBlocksInjection(policy, false) {
			setDecodedBody(resp, body)
			return nil
		}
	}
	if (len(policies) > 0 || len(page.policies) > 0) &&
		(page.script == nil || attribute(page.script.token, "nonce") < 0) {
		nonce = rand.Text()
	}
	frameSource := ""
	if u, err := url.Parse(platform); err == nil && (u.Scheme == httpsScheme || u.Scheme == httpScheme) && u.Host != "" && u.User == nil && session != "" && !strings.ContainsAny(u.Host+session, ",; \\!@*/\t\r\n") && url.PathEscape(session) == session {
		frameSource = u.Scheme + "://" + u.Host + "/embed/sessions/" + url.PathEscape(session) + "/"
	}
	csp := newPreviewCSP(origin, frameSource, nonce)
	page.webEnabled = webEnabled
	if !webEnabled {
		csp.lookup, csp.frames = "", ""
	}
	// Header.Values returns the original slice, so each policy stays in
	// its own header field and keeps its order.
	for i, policy := range policies {
		policies[i] = csp.rewritePolicies(policy)
	}
	injectURL := origin + ScriptPath
	rewritten := page.rewrite(body, injectURL, csp)

	setDecodedBody(resp, rewritten)
	if !bytes.Equal(body, rewritten) {
		resp.Header.Del("ETag")
		resp.Header.Del("Last-Modified")
	}
	if nonce != "" {
		resp.Header.Set("Cache-Control", "no-store")
	}
	return nil
}

func setDecodedBody(resp *http.Response, body []byte) {
	resp.Body = io.NopCloser(bytes.NewReader(body))
	resp.ContentLength = int64(len(body))
	resp.Header.Set("Content-Length", strconv.Itoa(len(body)))
	resp.Header.Del("Content-Encoding")
}
