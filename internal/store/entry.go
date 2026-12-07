package store

import (
	"regexp"
	"strconv"

	"github.com/alehmazok/skarnik_cli/internal/dict"
)

// Ref points at one word.
type Ref struct {
	Dict dict.Dict `json:"dict"`
	ID   int       `json:"id"`
}

// Entry is one dictionary article.
type Entry struct {
	Dict   dict.Dict `json:"dict"`
	ID     int       `json:"id"`
	Text   string    `json:"text"`
	Stress string    `json:"stress,omitempty"`
	// HTML is the translation markup (sanitized from skarnik.app, raw from the admin API).
	HTML string `json:"html"`
	// RedirectTo is set on aliases: the article to show instead.
	RedirectTo *Ref `json:"redirectTo,omitempty"`
}

var refPattern = regexp.MustCompile(`(?i)(?:^|/)(belrus|rusbel|tsbm)/0*(\d+)/?(?:[?#].*)?$`)

// ParseRef reads a word reference from `/tsbm/20127`, `/r/tsbm/20127`, `tsbm/20127`, a full skarnik.app URL or
// a legacy dictionary URL. It returns nil when s is not one.
func ParseRef(s string) *Ref {
	m := refPattern.FindStringSubmatch(s)
	if m == nil {
		return nil
	}
	id, err := strconv.Atoi(m[2])
	if err != nil || id <= 0 {
		return nil
	}
	d, err := dict.Parse(m[1])
	if err != nil {
		return nil
	}
	return &Ref{Dict: d, ID: id}
}
