package sanitize

import (
	"html"
	"io"
	"net/url"
	"regexp"
	"strings"
	"unicode"

	nethtml "golang.org/x/net/html"
)

var (
	mdRefLink = regexp.MustCompile(`(?m)^[ \t]{0,3}\[([^\]\n]+)\]:[ \t]*([^\n]*)$`)
)

// MarkdownURLAllowed reports whether a Markdown link destination is safe.
func MarkdownURLAllowed(dest string) bool {
	d := strings.TrimSpace(dest)
	d = html.UnescapeString(d)
	if strings.HasPrefix(d, "<") {
		if end := strings.Index(d, ">"); end >= 0 {
			d = d[1:end]
		}
	}
	if i := strings.IndexAny(d, " \t"); i >= 0 {
		rest := strings.TrimSpace(d[i:])
		if strings.HasPrefix(rest, "\"") || strings.HasPrefix(rest, "'") {
			d = d[:i]
		}
	}
	compact := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return -1
		}
		return r
	}, d)
	if compact != d || d == "" {
		return false
	}
	if strings.HasPrefix(d, "//") || strings.Contains(d, "\\") {
		return false
	}
	u, err := url.Parse(d)
	if err != nil {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "":
		return true
	case "http", "https":
		return u.Host != ""
	case "mailto":
		return true
	default:
		return false
	}
}

func stripRawHTML(in string) string {
	z := nethtml.NewTokenizer(strings.NewReader(in))
	var b strings.Builder
	skip := ""
	depth := 0
	for {
		tt := z.Next()
		if tt == nethtml.ErrorToken {
			if z.Err() != io.EOF {
				return ""
			}
			break
		}
		raw := string(z.Raw())
		switch tt {
		case nethtml.TextToken:
			if skip != "" {
				continue
			}
			var text strings.Builder
			for i := 0; i < len(raw); i++ {
				switch raw[i] {
				case '<':
					// Keep ordinary comparisons such as "a < b", which cannot start an HTML tag.
					if i+1 == len(raw) || raw[i+1] == ' ' || raw[i+1] == '\n' || raw[i+1] == '\t' || raw[i+1] == '=' {
						text.WriteByte(raw[i])
					}
				default:
					text.WriteByte(raw[i])
				}
			}
			b.WriteString(text.String())
		case nethtml.StartTagToken:
			name, _ := z.TagName()
			tag := string(name)
			if skip == "" {
				if safe, ok := safeFigureTag(z, tag, false); ok {
					b.WriteString(safe)
					continue
				}
			}
			if skip != "" {
				if tag == skip {
					depth++
				}
			} else if dropped[tag] {
				switch tag {
				case "input", "embed":
				default:
					skip, depth = tag, 1
				}
			}
		case nethtml.SelfClosingTagToken:
			name, _ := z.TagName()
			tag := string(name)
			if skip == "" {
				if safe, ok := safeFigureTag(z, tag, true); ok {
					b.WriteString(safe)
					continue
				}
			}
			if skip == "" && (tag == "script" || tag == "style" || tag == "iframe") {
				skip, depth = tag, 1
			}
		case nethtml.EndTagToken:
			name, _ := z.TagName()
			if skip == "" && figureEndTags[string(name)] {
				b.WriteString("</" + string(name) + ">")
				continue
			}
			if skip != "" && string(name) == skip {
				depth--
				if depth == 0 {
					skip = ""
				}
			}
		case nethtml.CommentToken, nethtml.DoctypeToken:
		}
	}
	return b.String()
}

// MarkdownSource strips raw HTML and unsafe links from Markdown while keeping
// ordinary Markdown syntax, so the result can still be edited, stored and exported.
func MarkdownSource(in string) string {
	if in == "" {
		return ""
	}
	s := in
	for i := 0; i < 8; i++ {
		next := stripRawHTML(s)
		next = stripUnsafeInlineLinks(next)
		next = mdRefLink.ReplaceAllStringFunc(next, func(m string) string {
			parts := mdRefLink.FindStringSubmatch(m)
			if MarkdownURLAllowed(parts[2]) {
				return m
			}
			return ""
		})
		// Autolinks to active schemes.
		next = stripDangerousAutolinks(next)
		if next == s {
			return s
		}
		s = next
	}
	return strings.ReplaceAll(strings.ReplaceAll(s, "<", ""), ">", "")
}

var mdAutoDanger = regexp.MustCompile(`<[^<>\n]*(?i:javascript|vbscript|data)[^<>\n]*:[^<>\n]*>`)

func stripDangerousAutolinks(s string) string {
	if !strings.Contains(s, "<") {
		return s
	}
	return mdAutoDanger.ReplaceAllString(s, "")
}

// stripUnsafeInlineLinks handles destinations containing balanced parentheses,
// such as javascript:alert(1).
func stripUnsafeInlineLinks(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		start := i
		open := i
		if s[i] == '!' && i+1 < len(s) && s[i+1] == '[' {
			open = i + 1
		}
		if s[open] != '[' {
			b.WriteByte(s[i])
			i++
			continue
		}
		closeRel := strings.IndexAny(s[open+1:], "]\n")
		if closeRel < 0 {
			b.WriteByte(s[i])
			i++
			continue
		}
		close := open + 1 + closeRel
		if s[close] != ']' || close+1 >= len(s) || s[close+1] != '(' {
			b.WriteString(s[start : open+1])
			i = open + 1
			continue
		}
		depth := 1
		end := -1
		for j := close + 2; j < len(s); j++ {
			if s[j] == '\n' {
				break
			}
			if s[j] == '\\' && j+1 < len(s) {
				j++
				continue
			}
			switch s[j] {
			case '(':
				depth++
			case ')':
				depth--
				if depth == 0 {
					end = j
				}
			}
			if end >= 0 {
				break
			}
		}
		label := s[open+1 : close]
		// Prefer an inner link when the label itself contains brackets.
		if strings.Contains(label, "[") {
			b.WriteString(s[start : open+1])
			i = open + 1
			continue
		}
		if end < 0 {
			endLine := strings.IndexByte(s[close+2:], '\n')
			finish := len(s)
			if endLine >= 0 {
				finish = close + 2 + endLine
			}
			dest := s[close+2 : finish]
			if !MarkdownURLAllowed(dest) {
				b.WriteString(label)
				i = finish
				continue
			}
			b.WriteString(s[start:finish])
			i = finish
			continue
		}
		dest := s[close+2 : end]
		if MarkdownURLAllowed(dest) {
			b.WriteString(s[start : end+1])
		} else {
			b.WriteString(label)
		}
		i = end + 1
	}
	return b.String()
}

// EditorY stores images as <figure data-layout="..."><img src alt title><figcaption>...<cite>...</cite></figcaption></figure>.
// Those tags are kept when they carry only these attributes and the image URL is safe; every other
// attribute (event handlers, styles) is dropped, and an image with an unsafe URL is removed.
var figureEndTags = map[string]bool{"figure": true, "figcaption": true, "cite": true}

func safeFigureTag(z *nethtml.Tokenizer, tag string, selfClosing bool) (string, bool) {
	attrs := map[string]string{}
	for {
		k, v, more := z.TagAttr()
		if len(k) > 0 {
			attrs[strings.ToLower(string(k))] = string(v)
		}
		if !more {
			break
		}
	}
	attr := func(name, value string) string {
		return " " + name + "=" + string(rune(34)) + html.EscapeString(value) + string(rune(34))
	}
	switch tag {
	case "figure":
		out := "<figure"
		if l := attrs["data-layout"]; l == "box" || l == "container" || l == "full" {
			out += attr("data-layout", l)
		}
		for _, a := range []string{"data-caption", "data-credit"} {
			if v, ok := attrs[a]; ok {
				out += attr(a, v)
			}
		}
		return out + ">", true
	case "img":
		src := strings.TrimSpace(attrs["src"])
		if src == "" || !MarkdownURLAllowed(src) {
			return "", true
		}
		out := "<img" + attr("src", src)
		for _, a := range []string{"alt", "title"} {
			if v, ok := attrs[a]; ok {
				out += attr(a, v)
			}
		}
		_ = selfClosing
		return out + ">", true
	case "figcaption", "cite":
		return "<" + tag + ">", true
	}
	return "", false
}
