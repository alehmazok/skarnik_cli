// Package render turns the legacy translation HTML into terminal text. Colours are mapped to roles the way
// skarnik_android's HtmlColorRole does, and shown with the terminal's own palette, so they read on light and
// dark backgrounds alike.
package render

import (
	"strings"
	"unicode"

	"golang.org/x/net/html"
)

// Role is what a colour in the legacy markup means.
type Role int

const (
	Plain Role = iota
	// Accent marks Belarusian/Russian headwords and their forms.
	Accent
	// Label marks grammar labels: «муж.», «смотрите», parts of speech.
	Label
	// Muted marks examples and sources.
	Muted
	// Hidden marks spacers drawn in the page background colour.
	Hidden
)

var roles = map[string]Role{
	"831b03": Accent, "0000a0": Accent, "4863a0": Accent,
	"008000": Label, "a52a2a": Label, "cc33ff": Label,
	"000000": Plain,
	"5f5f5f": Muted, "151b54": Muted,
	"ffffff": Hidden,
}

// RoleOf maps an HTML colour to its role; unknown colours are Plain.
func RoleOf(color string) Role {
	return roles[strings.ToLower(strings.TrimPrefix(strings.TrimSpace(color), "#"))]
}

// Style of a run of text.
type Style struct {
	Bold, Italic, Link bool
	Role               Role
}

// Span is a run of text in one style.
type Span struct {
	Text  string
	Style Style
}

// Line is one line of the article.
type Line []Span

// Parse splits translation HTML into lines of styled spans, with whitespace collapsed as a browser would.
func Parse(src string) []Line {
	doc, err := html.Parse(strings.NewReader("<body>" + src + "</body>"))
	if err != nil {
		return []Line{{{Text: strings.TrimSpace(src)}}}
	}
	p := &parser{}
	p.walk(doc, Style{})
	p.newline()
	return p.lines
}

type parser struct {
	lines []Line
	cur   Line
	// space is a pending collapsed space, written before the next visible text on the same line.
	space bool
}

var blocks = map[string]bool{"p": true, "div": true, "li": true, "tr": true, "h1": true, "h2": true, "h3": true}

func (p *parser) walk(n *html.Node, st Style) {
	switch n.Type {
	case html.TextNode:
		p.text(n.Data, st)
		return
	case html.ElementNode:
		switch n.Data {
		case "br":
			p.newline()
			return
		case "script", "style":
			return
		case "b", "strong":
			st.Bold = true
		case "i", "em":
			st.Italic = true
		case "a":
			st.Link = true
		case "font":
			for _, a := range n.Attr {
				if a.Key == "color" {
					st.Role = RoleOf(a.Val)
				}
			}
		}
		if blocks[n.Data] {
			p.newline()
			defer p.newline()
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		p.walk(c, st)
	}
}

func (p *parser) text(s string, st Style) {
	var b strings.Builder
	flush := func() {
		if b.Len() == 0 {
			return
		}
		if p.space && len(p.cur) > 0 {
			// A space inside one style keeps it (no gap in an underline); between styles it is plain.
			sp := Style{}
			if p.cur[len(p.cur)-1].Style == st {
				sp = st
			}
			p.append(" ", sp)
		}
		p.space = false
		p.append(b.String(), st)
		b.Reset()
	}
	for _, r := range s {
		if unicode.IsSpace(r) || r == ' ' {
			flush()
			p.space = true
			continue
		}
		b.WriteRune(r)
	}
	flush()
}

func (p *parser) append(s string, st Style) {
	if n := len(p.cur); n > 0 && p.cur[n-1].Style == st {
		p.cur[n-1].Text += s
		return
	}
	p.cur = append(p.cur, Span{Text: s, Style: st})
}

func (p *parser) newline() {
	if len(p.cur) > 0 {
		p.lines = append(p.lines, p.cur)
	}
	p.cur = nil
	p.space = false
}

// PlainText is the article without markup, one line per line.
func PlainText(src string) string {
	var b strings.Builder
	for i, l := range Parse(src) {
		if i > 0 {
			b.WriteByte('\n')
		}
		for _, s := range l {
			b.WriteString(s.Text)
		}
	}
	return b.String()
}

// ANSI writes a line with SGR escape codes, or plain when color is false.
func ANSI(l Line, color bool) string {
	var b strings.Builder
	for _, s := range l {
		if !color || s.Style == (Style{}) {
			b.WriteString(s.Text)
			continue
		}
		b.WriteString(SGR(s.Style))
		b.WriteString(s.Text)
		b.WriteString("\x1b[0m")
	}
	return b.String()
}

// SGR is the escape sequence that starts a style.
func SGR(st Style) string {
	var codes []string
	if st.Bold {
		codes = append(codes, "1")
	}
	if st.Italic {
		codes = append(codes, "3")
	}
	switch st.Role {
	case Accent:
		codes = append(codes, "1", "31")
	case Label:
		codes = append(codes, "32")
	case Muted:
		codes = append(codes, "2")
	}
	if st.Link {
		codes = append(codes, "4", "36")
	}
	if len(codes) == 0 {
		return ""
	}
	return "\x1b[" + strings.Join(codes, ";") + "m"
}
