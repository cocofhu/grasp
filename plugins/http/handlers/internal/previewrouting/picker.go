package previewrouting

import (
	"bytes"
	"io"
	"slices"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

const (
	ScriptPath      = "/__grasp/preview-pick.js"
	EmbedOriginPath = "/__grasp/embed-origin"
)

type htmlTag struct {
	start, end int
	token      html.Token
}

type previewHTML struct {
	webEnabled bool
	insertAt   int
	script     *htmlTag
	policies   []htmlTag
}

func scanHTML(doc []byte, origin string) previewHTML {
	page := previewHTML{insertAt: len(doc)}
	tokens := html.NewTokenizer(bytes.NewReader(doc))
	offset, templates := 0, 0
	for kind := tokens.Next(); kind != html.ErrorToken; kind = tokens.Next() {
		start := offset
		offset += len(tokens.Raw())
		switch kind {
		case html.StartTagToken, html.SelfClosingTagToken:
			token := tokens.Token()
			if token.DataAtom == atom.Template {
				templates++
			}
			if templates > 0 {
				continue
			}
			page.recordTag(token, start, offset, origin)
		case html.EndTagToken:
			switch tokens.Token().DataAtom {
			case atom.Template:
				if templates > 0 {
					templates--
				}
			case atom.Body, atom.Html:
				if templates == 0 && page.insertAt == len(doc) {
					page.insertAt = start
				}
			default:
				continue
			}
		default:
			continue
		}
	}
	// An incomplete tag is still in the source. Keep the insertion ahead of
	// those bytes so they cannot absorb the injected script.
	if tokens.Err() == io.EOF && page.insertAt == len(doc) {
		page.insertAt = offset
	}
	return page
}

func attribute(token html.Token, key string) int {
	for i, attr := range token.Attr {
		if attr.Key == key {
			return i
		}
	}
	return -1
}

func (p previewHTML) rewrite(doc []byte, scriptURL string, csp previewCSP) []byte {
	var out bytes.Buffer
	at := 0
	write := func(start, end int, text string) {
		out.Write(doc[at:start])
		out.WriteString(text)
		at = end
	}
	writeScript := func() {
		start, end := p.insertAt, p.insertAt
		token := html.Token{Type: html.StartTagToken, Data: "script", Attr: []html.Attribute{{Key: "src", Val: scriptURL}}}
		closeTag := "</script>"
		if p.script != nil {
			start, end, token, closeTag = p.script.start, p.script.end, p.script.token, ""
		}
		const webAttr = "data-grasp-web"
		addNonce := csp.nonce != "" && attribute(token, "nonce") < 0
		if p.script != nil && !addNonce && p.webEnabled == (attribute(token, webAttr) >= 0) {
			return
		}
		if addNonce {
			token.Attr = append(token.Attr, html.Attribute{Key: "nonce", Val: csp.nonce})
		}
		token.Attr = slices.DeleteFunc(token.Attr, func(attr html.Attribute) bool { return attr.Key == webAttr })
		if p.webEnabled {
			token.Attr = append(token.Attr, html.Attribute{Key: webAttr})
		}
		write(start, end, token.String()+closeTag)
	}
	scriptAt := p.insertAt
	if p.script != nil {
		scriptAt = p.script.start
	}
	scriptWritten := false
	for _, meta := range p.policies {
		if !scriptWritten && scriptAt < meta.start {
			writeScript()
			scriptWritten = true
		}
		token := meta.token
		content := attribute(token, "content")
		old := token.Attr[content].Val
		if policy := csp.rewritePolicy(old); policy != old {
			token.Attr[content].Val = policy
			write(meta.start, meta.end, token.String())
		}
	}
	if !scriptWritten {
		writeScript()
	}
	out.Write(doc[at:])
	return out.Bytes()
}

func (p *previewHTML) recordTag(token html.Token, start, end int, origin string) {
	if token.DataAtom == atom.Meta {
		equiv := attribute(token, "http-equiv")
		if equiv >= 0 && strings.EqualFold(token.Attr[equiv].Val, cspHeader) && attribute(token, "content") >= 0 {
			p.policies = append(p.policies, htmlTag{start, end, token})
		}
		return
	}
	if token.DataAtom != atom.Script || p.script != nil {
		return
	}
	src := attribute(token, "src")
	if src < 0 {
		return
	}
	path := strings.TrimSpace(token.Attr[src].Val)
	path, _, _ = strings.Cut(path, "?")
	path, _, _ = strings.Cut(path, "#")
	if path == ScriptPath || path == origin+ScriptPath {
		p.script = &htmlTag{start, end, token}
	}
}
