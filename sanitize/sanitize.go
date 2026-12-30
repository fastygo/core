// Package sanitize cleans rich text HTML on the server with an allowlist, and checks uploads by their bytes.
package sanitize

import (
	"bytes"
	"net/http"
	"net/url"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

var allowed = map[string]bool{
	"p": true, "br": true, "strong": true, "b": true, "em": true, "i": true, "u": true, "s": true,
	"ul": true, "ol": true, "li": true, "blockquote": true, "pre": true, "code": true,
	"h1": true, "h2": true, "h3": true, "h4": true, "a": true, "hr": true,
	"table": true, "thead": true, "tbody": true, "tr": true, "th": true, "td": true,
}

// Elements whose content is dropped together with the element.
var dropped = map[string]bool{
	"script": true, "style": true, "iframe": true, "object": true, "embed": true, "noscript": true,
	"template": true, "svg": true, "math": true, "form": true, "input": true, "button": true, "textarea": true, "select": true,
}

// HTML returns in with disallowed elements and every attribute except safe links removed.
func HTML(in string) string {
	if in == "" {
		return ""
	}
	ctx := &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div}
	nodes, err := html.ParseFragment(strings.NewReader(in), ctx)
	if err != nil {
		return html.EscapeString(in)
	}
	var buf bytes.Buffer
	for _, n := range nodes {
		writeClean(&buf, n)
	}
	return buf.String()
}

func writeClean(buf *bytes.Buffer, n *html.Node) {
	switch n.Type {
	case html.TextNode:
		buf.WriteString(html.EscapeString(n.Data))
		return
	case html.ElementNode:
		tag := strings.ToLower(n.Data)
		if dropped[tag] {
			return
		}
		if !allowed[tag] {
			children(buf, n)
			return
		}
		buf.WriteByte('<')
		buf.WriteString(tag)
		if tag == "a" {
			if href := safeHref(attr(n, "href")); href != "" {
				buf.WriteString(` href="` + html.EscapeString(href) + `" rel="noopener noreferrer"`)
			}
		}
		buf.WriteByte('>')
		if tag != "br" && tag != "hr" {
			children(buf, n)
			buf.WriteString("</" + tag + ">")
		}
	}
}

func children(buf *bytes.Buffer, n *html.Node) {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		writeClean(buf, c)
	}
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) {
			return a.Val
		}
	}
	return ""
}

func safeHref(h string) string {
	h = strings.TrimSpace(h)
	if h == "" {
		return ""
	}
	if strings.HasPrefix(h, "//") || strings.HasPrefix(h, "/\\") {
		return ""
	}
	if strings.HasPrefix(h, "/") || strings.HasPrefix(h, "#") {
		return h
	}
	u, err := url.Parse(h)
	if err != nil {
		return ""
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "mailto":
		return h
	}
	return ""
}

// Upload describes a checked upload.
type Upload struct {
	MIME  string `json:"mime"`
	Image bool   `json:"image"`
}

var uploadTypes = map[string]bool{
	"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true,
	"application/pdf": true, "text/plain; charset=utf-8": true,
}

// CheckUpload decides the type from the content bytes, never from the file name or the declared type.
// SVG and HTML are refused because they can carry script.
func CheckUpload(data []byte) (Upload, bool) {
	mime := http.DetectContentType(data)
	// Sniffed text can still be markup (SVG, HTML) that a browser may run as script.
	if strings.HasPrefix(mime, "text/plain") {
		head := strings.ToLower(string(data[:min(len(data), 1024)]))
		if strings.Contains(head, "<svg") || strings.Contains(head, "<html") || strings.Contains(head, "<script") || strings.Contains(head, "<?xml") {
			return Upload{MIME: "text/html"}, false
		}
	}
	if !uploadTypes[mime] {
		return Upload{MIME: mime}, false
	}
	return Upload{MIME: mime, Image: strings.HasPrefix(mime, "image/")}, true
}
