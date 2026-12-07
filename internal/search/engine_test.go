package search

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/alehmazok/skarnik_cli/internal/dict"
)

func w(d dict.Dict, id int, text string) Word { return Word{Dict: d, ID: id, Text: text} }

var words = []Word{
	w(dict.BelRus, 1, "прывітанне"),
	w(dict.BelRus, 2, "прывітальны"),
	w(dict.RusBel, 3, "привет"),
	w(dict.RusBel, 4, "дом"),
	w(dict.BelRus, 5, "дом"),
	w(dict.TSBM, 6, "дом"),
	w(dict.RusBel, 7, "домашний"),
	w(dict.TSBM, 8, "Мінск"),
	w(dict.RusBel, 9, "здравствуйте"),
	w(dict.BelRus, 10, "ёлка"),
	w(dict.BelRus, 11, "з‘езд"),
	w(dict.RusBel, 12, "съезд"),
}

func ids(r Result) []string {
	out := []string{}
	for _, x := range r.Words {
		out = append(out, fmt.Sprintf("%s/%d", x.Dict, x.ID))
	}
	return out
}

func eq(t *testing.T, got, want []string) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestSearch(t *testing.T) {
	e := New(words)

	t.Run("prefix in alphabetical order", func(t *testing.T) {
		eq(t, ids(e.Search("прыв", "")), []string{"belrus/2", "belrus/1"})
	})
	t.Run("same text ordered rusbel, belrus, tsbm", func(t *testing.T) {
		eq(t, ids(e.Search("дом", "")), []string{"rusbel/4", "belrus/5", "tsbm/6", "rusbel/7"})
	})
	t.Run("case-insensitive, keeps spelling", func(t *testing.T) {
		r := e.Search("мінск", "")
		if !reflect.DeepEqual(r.Words, []Word{w(dict.TSBM, 8, "Мінск")}) {
			t.Fatal(r.Words)
		}
	})
	t.Run("Russian keyboard", func(t *testing.T) {
		eq(t, ids(e.Search("прывитанне", "")), []string{"belrus/1"})
		eq(t, ids(e.Search("елка", "")), []string{"belrus/10"})
		eq(t, ids(e.Search("з'езд", "")), []string{"belrus/11"})
	})
	t.Run("typo by edit distance", func(t *testing.T) {
		eq(t, ids(e.Search("прывітане", "")), []string{"belrus/1"})
	})
	t.Run("no fuzzy under 3 letters", func(t *testing.T) {
		eq(t, ids(e.Search("йй", "")), []string{})
	})
	t.Run("glued preposition", func(t *testing.T) {
		r := e.Search("вздравствуйте", "")
		if !r.UsedPrepositionFallback {
			t.Fatal("expected fallback")
		}
		eq(t, ids(r), []string{"rusbel/9"})
	})
	t.Run("filter by dictionary", func(t *testing.T) {
		eq(t, ids(e.Search("дом", dict.TSBM)), []string{"tsbm/6"})
		eq(t, ids(e.Search("дом", dict.RusBel)), []string{"rusbel/4", "rusbel/7"})
	})
	t.Run("empty and nonsense", func(t *testing.T) {
		eq(t, ids(e.Search("   ", "")), []string{})
		eq(t, ids(e.Search("щщщщщщщщ", "")), []string{})
	})
	t.Run("mask matches after word matches", func(t *testing.T) {
		eq(t, ids(e.Search("прывитальн", "")), []string{"belrus/2"})
	})
}

func TestStageLimit(t *testing.T) {
	var many []Word
	for i := 0; i < 40; i++ {
		many = append(many, w(dict.BelRus, 100+i, fmt.Sprintf("слова%02d", i)))
	}
	r := New(many).Search("слова", "")
	if len(r.Words) != 2*ResultLimit {
		t.Fatalf("got %d words", len(r.Words))
	}
	for i, x := range r.Words {
		if x.Text != many[i].Text {
			t.Fatalf("word %d = %s", i, x.Text)
		}
	}
}

func TestHelpers(t *testing.T) {
	if got := ApplySubstitutions("щи'ъе"); got != "ўі‘‘ё" {
		t.Fatal(got)
	}
	if s, ok := StripGluedPrefix("ўдом"); !ok || s != "дом" {
		t.Fatal(s)
	}
	if _, ok := StripGluedPrefix("дом"); ok {
		t.Fatal("дом")
	}
	if _, ok := StripGluedPrefix("в"); ok {
		t.Fatal("в")
	}
	for _, c := range []struct {
		a, b string
		d    int
	}{{"дмо", "дом", 1}, {"кот", "кіт", 1}, {"", "дом", 3}, {"абв", "абв", 0}} {
		if got := DamerauLevenshtein(c.a, c.b); got != c.d {
			t.Fatalf("%s/%s = %d", c.a, c.b, got)
		}
	}
}

func TestBoundedAgreesWithFull(t *testing.T) {
	letters := []rune("абвгдё")
	var ws []string
	for i := 0; i < 400; i++ {
		var s []rune
		for n := i; len(s) < 3+i%4; n = n/6 + len(s) + 1 {
			s = append(s, letters[n%6])
		}
		ws = append(ws, string(s))
	}
	for _, a := range ws[:40] {
		for _, b := range ws {
			full := DamerauLevenshtein(a, b)
			for _, m := range []int{1, 2} {
				want := m + 1
				if full <= m {
					want = full
				}
				if got := BoundedDamerauLevenshtein(a, b, m); got != want {
					t.Fatalf("%s/%s max %d: %d, want %d", a, b, m, got, want)
				}
			}
		}
	}
	if got := BoundedDamerauLevenshtein("абвгдежз", "зжедгвба", 2); got != 3 {
		t.Fatal(got)
	}
	if got := BoundedDamerauLevenshtein("бадзе", "абдзе", 1); got != 1 {
		t.Fatal(got)
	}
}
