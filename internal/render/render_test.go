package render

import (
	"strings"
	"testing"
)

const sample = "\n   <i>1)</i> <font size=\"+2\" color=\"#831b03\">канфіскаваны, адабраны</font><br />  <i>2)</i>&nbsp;<font color=\"#831B03\">зняты</font><br /><br />" +
	"<i><font color=\"#008000\">смотрите</font></i> <a href=\"/r/rusbel/27891\">изъять</a>\n   "

func TestPlainText(t *testing.T) {
	want := "1) канфіскаваны, адабраны\n2) зняты\nсмотрите изъять"
	if got := PlainText(sample); got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestStyles(t *testing.T) {
	lines := Parse(sample)
	if len(lines) != 3 {
		t.Fatalf("%d lines", len(lines))
	}
	first := lines[0]
	if first[0].Style != (Style{Italic: true}) || first[0].Text != "1)" {
		t.Fatalf("%+v", first[0])
	}
	if first[2].Style.Role != Accent || first[2].Text != "канфіскаваны, адабраны" {
		t.Fatalf("%+v", first[2])
	}
	last := lines[2]
	if last[0].Style != (Style{Italic: true, Role: Label}) {
		t.Fatalf("%+v", last[0])
	}
	if !last[len(last)-1].Style.Link {
		t.Fatalf("%+v", last)
	}
}

func TestRoleOf(t *testing.T) {
	for c, r := range map[string]Role{"#831b03": Accent, "0000A0": Accent, "#A52A2A": Label, "#5f5f5f": Muted, "#FFFFFF": Hidden, "#123456": Plain} {
		if RoleOf(c) != r {
			t.Errorf("%s", c)
		}
	}
}

func TestANSI(t *testing.T) {
	l := Line{{Text: "a "}, {Text: "b", Style: Style{Role: Accent}}}
	if got := ANSI(l, false); got != "a b" {
		t.Fatal(got)
	}
	got := ANSI(l, true)
	if !strings.Contains(got, "\x1b[1;31mb\x1b[0m") || !strings.HasPrefix(got, "a ") {
		t.Fatalf("%q", got)
	}
}

func TestBlockTagsAndBrokenHTML(t *testing.T) {
	if got := PlainText("<p>адзін</p><div>два <b>тры"); got != "адзін\nдва тры" {
		t.Fatalf("%q", got)
	}
}
