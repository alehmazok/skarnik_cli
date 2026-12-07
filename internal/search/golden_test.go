package search

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/alehmazok/skarnik_cli/internal/dict"
)

// TestGolden checks the engine against the apps' results for 50 queries (testdata/app-search.json, copied from
// skarnik.app's lib/search/__fixtures__). It needs the real index: set SKARNIK_TEST_INDEX to a folder with
// belrus.tsv, rusbel.tsv and tsbm.tsv from https://skarnik.app/offline-data/index/<dict> (CI downloads them).
// As in skarnik.app's scripts/check-search.ts, words with identical text may come in another order.
func TestGolden(t *testing.T) {
	dir := os.Getenv("SKARNIK_TEST_INDEX")
	if dir == "" {
		t.Skip("SKARNIK_TEST_INDEX not set")
	}
	var words []Word
	for _, d := range dict.All {
		f, err := os.Open(filepath.Join(dir, string(d)+".tsv"))
		if err != nil {
			t.Fatal(err)
		}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			id, text, ok := strings.Cut(sc.Text(), "\t")
			n, err := strconv.Atoi(id)
			if ok && err == nil {
				words = append(words, Word{Dict: d, ID: n, Text: text})
			}
		}
		f.Close()
	}
	if len(words) < 300_000 {
		t.Fatalf("index has only %d words", len(words))
	}
	b, err := os.ReadFile("testdata/app-search.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Queries map[string]struct {
			UsedPrepositionFallback bool     `json:"usedPrepositionFallback"`
			IDs                     []string `json:"ids"`
		} `json:"queries"`
	}
	if err := json.Unmarshal(b, &fixture); err != nil {
		t.Fatal(err)
	}
	e := New(words)
	for q, want := range fixture.Queries {
		r := e.Search(q, "")
		var got []string
		for _, w := range r.Words {
			got = append(got, fmt.Sprintf("%s/%d", w.Dict, w.ID))
		}
		gs, ws := slices.Sorted(slices.Values(got)), slices.Sorted(slices.Values(want.IDs))
		if !slices.Equal(gs, ws) || r.UsedPrepositionFallback != want.UsedPrepositionFallback {
			t.Errorf("%s:\n got  %v (fallback %v)\n want %v (fallback %v)", q, got, r.UsedPrepositionFallback, want.IDs, want.UsedPrepositionFallback)
		}
	}
}
