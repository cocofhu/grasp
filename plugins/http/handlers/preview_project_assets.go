package handlers

import (
	"net/url"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// A sandboxed document has an opaque origin. Its default module and fetch
// requests omit the mount cookie even for local resources. Set credentials
// only for this preview's mount and preserve explicit credential opt-outs.
const projectFetchShim = `<script>(function(){
const mount=location.pathname.match(/^\/preview\/[^/]+\/\d+\//)?.[0],send=window.fetch;
if(!mount||!send)return;
window.fetch=function(input,options){
const mode=options?.credentials??input?.credentials;
if(!mode||mode==='same-origin'){
const url=new URL(input?.url??input,document.baseURI);
if(url.origin===location.origin&&url.pathname.startsWith(mount))options={...options,credentials:'include'};
}
return send.call(this,input,options);
};
})()</script>`

// Keep external resources, script contents, comments and unrelated markup
// byte-for-byte intact. Do not add credentials to a document with its own
// base URL, since even relative links can then point at another host.
func projectAssetHTML(doc, prefix string) string {
	if reHasBase.MatchString(doc) {
		return doc
	}
	var out strings.Builder
	tokens := html.NewTokenizer(strings.NewReader(doc))
	at, offset := 0, 0
	for kind := tokens.Next(); kind != html.ErrorToken; kind = tokens.Next() {
		start := offset
		offset += len(tokens.Raw())
		if kind != html.StartTagToken && kind != html.SelfClosingTagToken {
			continue
		}
		tag := tokens.Token()
		if !projectAssetTag(&tag, prefix) {
			continue
		}
		out.WriteString(doc[at:start])
		out.WriteString(tag.String())
		at = offset
	}
	if at == 0 {
		return doc
	}
	out.WriteString(doc[at:])
	return out.String()
}

func projectAssetTag(tag *html.Token, prefix string) bool {
	if tag.DataAtom != atom.Script && tag.DataAtom != atom.Link {
		return false
	}
	var src string
	module, cross := false, -1
	for i, a := range tag.Attr {
		switch atom.Lookup([]byte(a.Key)) {
		case atom.Src, atom.Href:
			src = a.Val
		case atom.Type:
			module = strings.EqualFold(a.Val, "module")
		case atom.Rel:
			module = strings.EqualFold(a.Val, "modulepreload")
		case atom.Crossorigin:
			cross = i
		}
	}
	if !module && cross == -1 {
		return false
	}
	u, err := url.Parse(strings.TrimSpace(src))
	if err != nil || u.IsAbs() || u.Host != "" || strings.Contains(u.Path, "\\") ||
		strings.HasPrefix(u.Path, "/") && !strings.HasPrefix(u.Path, prefix) {
		return false
	}
	if cross >= 0 {
		tag.Attr[cross].Val = "use-credentials"
	} else {
		tag.Attr = append(tag.Attr, html.Attribute{Key: "crossorigin", Val: "use-credentials"})
	}
	return true
}
