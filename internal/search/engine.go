// Package search is the Skarnik word search, ported from skarnik.app's lib/search/engine.ts (itself a port of
// skarnik_android's SearchWordsUseCase), so the CLI finds the same words in the same order as the apps.
//
//  1. Lowercase the query.
//  2. Prefix match on the lowercased word, then on its letter mask, each for the query as typed and with
//     Substitutions applied. Up to ResultLimit words per stage, ordered by the field.
//  3. Nothing found and at least 3 letters: Damerau–Levenshtein over the words filed under the query's first
//     letter (distance 1 up to 5 letters, else 2).
//  4. Still nothing: if the query starts with a one-letter preposition typed glued to the next word, run 2–3
//     once more without it.
package search

import (
	"cmp"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/alehmazok/skarnik_cli/internal/dict"
)

const (
	// ResultLimit is the number of results per stage (AppConfig.wordsSearchLimit in the apps).
	ResultLimit         = 15
	fuzzyMinQueryLength = 3
	fuzzyShortQuery     = 5
	// fuzzyCandidateLimit covers the largest first-letter bucket («п», ~62k words).
	fuzzyCandidateLimit = 65_000
)

// substitutions maps Russian letters (and the ASCII apostrophe) to their Belarusian counterparts.
var substitutions = strings.NewReplacer("и", "і", "е", "ё", "щ", "ў", "ъ", "‘", "'", "‘")

// gluedPrefix holds one-letter prepositions and conjunctions that people type glued to the next word.
var gluedPrefix = map[rune]bool{'а': true, 'в': true, 'ж': true, 'з': true, 'и': true, 'і': true, 'к': true, 'о': true, 'с': true, 'у': true, 'ў': true}

// dictOrder breaks ties between words with the same text: Рус-Бел, Бел-Рус, Тлумачальны, like the apps' index.
var dictOrder = map[dict.Dict]int{dict.RusBel: 0, dict.BelRus: 1, dict.TSBM: 2}

// Word is one headword of the index.
type Word struct {
	Dict dict.Dict `json:"dict"`
	ID   int       `json:"id"`
	Text string    `json:"text"`
}

// Result is the outcome of a search.
type Result struct {
	Words []Word `json:"words"`
	// UsedPrepositionFallback is true when the words were found only after dropping a glued preposition.
	UsedPrepositionFallback bool `json:"usedPrepositionFallback"`
}

// ApplySubstitutions maps Russian letters to Belarusian ones.
func ApplySubstitutions(s string) string { return substitutions.Replace(s) }

// StripGluedPrefix returns the query without a leading glued preposition letter, or "" and false.
func StripGluedPrefix(q string) (string, bool) {
	r := []rune(q)
	if len(r) >= 2 && gluedPrefix[r[0]] {
		return string(r[1:]), true
	}
	return "", false
}

// Engine searches an in-memory index. It is safe for concurrent searches.
type Engine struct {
	rows     []Word
	lwords   []string
	masks    []string
	byLword  []int32
	byMask   []int32
	byLetter map[rune][]int32
}

// New builds an engine over words (in any order).
func New(words []Word) *Engine {
	rows := slices.Clone(words)
	slices.SortStableFunc(rows, func(a, b Word) int {
		if c := cmp.Compare(dictOrder[a.Dict], dictOrder[b.Dict]); c != 0 {
			return c
		}
		return cmp.Compare(a.ID, b.ID)
	})
	e := &Engine{rows: rows, lwords: make([]string, len(rows)), masks: make([]string, len(rows)), byLetter: map[rune][]int32{}}
	for i, w := range rows {
		e.lwords[i] = strings.ToLower(w.Text)
		if r := firstRune(e.lwords[i]); r != 0 {
			e.byLetter[r] = append(e.byLetter[r], int32(i))
		}
	}
	// The two sorts are independent and take most of the start-up time: run them side by side.
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		e.byLword = sortedBy(e.lwords)
	}()
	for i, l := range e.lwords {
		e.masks[i] = ApplySubstitutions(l)
	}
	e.byMask = sortedBy(e.masks)
	wg.Wait()
	return e
}

// Size is the number of words in the index.
func (e *Engine) Size() int { return len(e.rows) }

func sortedBy(keys []string) []int32 {
	idx := make([]int32, len(keys))
	for i := range idx {
		idx[i] = int32(i)
	}
	// Go compares strings bytewise; for UTF-8 that is code point order, the same as JS for Cyrillic.
	// Ties keep index row order.
	slices.SortFunc(idx, func(a, b int32) int {
		if c := strings.Compare(keys[a], keys[b]); c != 0 {
			return c
		}
		return cmp.Compare(a, b)
	})
	return idx
}

func firstRune(s string) rune {
	for _, r := range s {
		return r
	}
	return 0
}

// Search runs the query over all dictionaries, or only d when it is not empty.
func (e *Engine) Search(query string, d dict.Dict) Result {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return Result{Words: []Word{}}
	}
	rows := e.searchOnce(q, d)
	if len(rows) == 0 {
		if stripped, ok := StripGluedPrefix(q); ok {
			return Result{Words: e.hits(e.searchOnce(stripped, d)), UsedPrepositionFallback: true}
		}
	}
	return Result{Words: e.hits(rows)}
}

func (e *Engine) hits(rows []int32) []Word {
	out := make([]Word, len(rows))
	for i, r := range rows {
		out[i] = e.rows[r]
	}
	return out
}

func (e *Engine) searchOnce(q string, d dict.Dict) []int32 {
	sub := ApplySubstitutions(q)
	prefixes := []string{q}
	if sub != q {
		prefixes = append(prefixes, sub)
	}
	byWord := e.findByPrefix(e.byLword, e.lwords, prefixes, nil, d)
	excluded := make(map[int32]bool, len(byWord))
	for _, r := range byWord {
		excluded[r] = true
	}
	byMask := e.findByPrefix(e.byMask, e.masks, prefixes, excluded, d)
	exact := append(byWord, byMask...)
	if len(exact) > 0 || len([]rune(q)) < fuzzyMinQueryLength {
		return exact
	}
	return e.fuzzy(sub, d)
}

type cursor struct {
	pos    int
	prefix string
}

// findByPrefix returns rows whose key starts with any prefix, in key order, leaving out excluded.
func (e *Engine) findByPrefix(sorted []int32, keys []string, prefixes []string, excluded map[int32]bool, d dict.Dict) []int32 {
	cursors := make([]*cursor, len(prefixes))
	for i, p := range prefixes {
		pos := sort.Search(len(sorted), func(k int) bool { return keys[sorted[k]] >= p })
		cursors[i] = &cursor{pos: pos, prefix: p}
	}
	matches := func(c *cursor) bool { return c.pos < len(sorted) && strings.HasPrefix(keys[sorted[c.pos]], c.prefix) }
	var result []int32
	seen := map[int32]bool{}
	for len(result) < ResultLimit {
		var best *cursor
		for _, c := range cursors {
			if !matches(c) {
				continue
			}
			if best == nil {
				best = c
				continue
			}
			kc, kb := keys[sorted[c.pos]], keys[sorted[best.pos]]
			if kc < kb || (kc == kb && c.pos < best.pos) {
				best = c
			}
		}
		if best == nil {
			break
		}
		row := sorted[best.pos]
		for _, c := range cursors {
			if matches(c) && sorted[c.pos] == row {
				c.pos++
			}
		}
		if seen[row] || excluded[row] || (d != "" && e.rows[row].Dict != d) {
			continue
		}
		seen[row] = true
		result = append(result, row)
	}
	return result
}

func (e *Engine) fuzzy(q string, d dict.Dict) []int32 {
	bucket := e.byLetter[firstRune(q)]
	if len(bucket) == 0 {
		return nil
	}
	qr := []rune(q)
	maxDist := 2
	if len(qr) <= fuzzyShortQuery {
		maxDist = 1
	}
	type scored struct {
		row  int32
		dist int
	}
	var found []scored
	var buf []uint16
	for k, row := range bucket {
		if k >= fuzzyCandidateLimit {
			break
		}
		if d != "" && e.rows[row].Dict != d {
			continue
		}
		wr := []rune(e.lwords[row])
		if abs(len(wr)-len(qr)) > maxDist {
			continue
		}
		var dist int
		dist, buf = boundedDL(qr, wr, maxDist, buf)
		if dist <= maxDist {
			found = append(found, scored{row, dist})
		}
	}
	sort.SliceStable(found, func(i, j int) bool {
		if found[i].dist != found[j].dist {
			return found[i].dist < found[j].dist
		}
		return e.lwords[found[i].row] < e.lwords[found[j].row]
	})
	if len(found) > ResultLimit {
		found = found[:ResultLimit]
	}
	out := make([]int32, len(found))
	for i, s := range found {
		out[i] = s.row
	}
	return out
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// DamerauLevenshtein is the optimal string alignment distance between a and b.
func DamerauLevenshtein(a, b string) int {
	d, _ := boundedDL([]rune(a), []rune(b), 1<<30, nil)
	return d
}

// BoundedDamerauLevenshtein is DamerauLevenshtein capped at limit+1; it stops as soon as the distance must exceed limit.
func BoundedDamerauLevenshtein(a, b string, limit int) int {
	d, _ := boundedDL([]rune(a), []rune(b), limit, nil)
	return d
}

func boundedDL(a, b []rune, limit int, buf []uint16) (int, []uint16) {
	if len(a) == 0 || len(b) == 0 {
		return min(max(len(a), len(b)), limit+1), buf
	}
	cols := len(b) + 1
	size := (len(a) + 1) * cols
	if len(buf) < size {
		buf = make([]uint16, size)
	}
	d := buf
	for i := 0; i <= len(a); i++ {
		d[i*cols] = uint16(i)
	}
	for j := 0; j <= len(b); j++ {
		d[j] = uint16(j)
	}
	rowMin := func(start int) int {
		m := d[start]
		for j := 1; j < cols; j++ {
			m = min(m, d[start+j])
		}
		return int(m)
	}
	for i := 1; i <= len(a); i++ {
		rm := int(d[i*cols])
		for j := 1; j <= len(b); j++ {
			cost := uint16(1)
			if a[i-1] == b[j-1] {
				cost = 0
			}
			v := min(d[(i-1)*cols+j]+1, d[i*cols+j-1]+1, d[(i-1)*cols+j-1]+cost)
			if i >= 2 && j >= 2 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
				v = min(v, d[(i-2)*cols+j-2]+cost)
			}
			d[i*cols+j] = v
			rm = min(rm, int(v))
		}
		if rm > limit && i >= 2 && rowMin((i-1)*cols) > limit {
			return limit + 1, buf
		}
	}
	return min(int(d[len(a)*cols+len(b)]), limit+1), buf
}
