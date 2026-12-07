// Package fakesite is an in-memory skarnik.app (and admin API) for tests.
package fakesite

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/alehmazok/skarnik_cli/internal/dict"
	"github.com/alehmazok/skarnik_cli/internal/search"
)

// Word is one row of the fake dictionary.
type Word struct {
	Dict       dict.Dict
	ID         int
	Text       string
	Stress     string
	HTML       string
	RedirectTo string // "tsbm/20127"
}

// Site serves the fake data. Counters say how often each kind of request came.
type Site struct {
	*httptest.Server
	mu    sync.Mutex
	words []Word
	// Unavailable503 makes the next n manifest requests answer 503 with Retry-After: 1.
	Unavailable503 int
	// Down makes every skarnik.app route answer 500 (the admin routes keep working).
	Down bool

	Manifests, Shards, Searches, Admin int
}

// New starts a site with words.
func New(words []Word) *Site {
	s := &Site{words: words}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	return s
}

// SetWords replaces the data (to simulate an edit on the server).
func (s *Site) SetWords(words []Word) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.words = words
}

func (s *Site) shards() map[dict.Dict]map[int][]Word {
	out := map[dict.Dict]map[int][]Word{}
	for _, w := range s.words {
		if out[w.Dict] == nil {
			out[w.Dict] = map[int][]Word{}
		}
		out[w.Dict][w.ID/10000] = append(out[w.Dict][w.ID/10000], w)
	}
	return out
}

func encode(ws []Word) []byte {
	sort.Slice(ws, func(i, j int) bool { return ws[i].ID < ws[j].ID })
	var b bytes.Buffer
	for _, w := range ws {
		var stress any
		if w.Stress != "" {
			stress = w.Stress
		}
		var redirect any
		if d, id, ok := strings.Cut(w.RedirectTo, "/"); ok {
			n, _ := strconv.Atoi(id)
			redirect = map[string]any{"dict": d, "id": n}
		}
		// Same key order as skarnik.app (id first), which the store relies on to skip lines quickly.
		line := []byte(fmt.Sprintf(`{"id":%d,"text":%q,"stress":%s,"html":%s,"redirectTo":%s}`, w.ID, w.Text, mustJSON(stress), mustJSON(w.HTML), mustJSON(redirect)))
		b.Write(line)
		b.WriteByte('\n')
	}
	return b.Bytes()
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func hash(b []byte) string {
	h := fnv.New32a()
	h.Write(b)
	return fmt.Sprintf("%08x", h.Sum32())
}

func gz(b []byte) []byte {
	var out bytes.Buffer
	w := gzip.NewWriter(&out)
	w.Write(b)
	w.Close()
	return out.Bytes()
}

func (s *Site) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	path := r.URL.Path
	if strings.HasPrefix(path, "/api/words/") {
		s.Admin++
		parts := strings.Split(strings.Trim(path, "/"), "/")
		id, _ := strconv.Atoi(parts[3])
		for _, x := range s.words {
			if string(x.Dict) == parts[2] && x.ID == id {
				var redirect any
				if x.RedirectTo != "" {
					redirect = "/" + x.RedirectTo
				}
				json.NewEncoder(w).Encode(map[string]any{"text": x.Text, "translation": x.HTML, "stress": nil, "redirect_to": redirect})
				return
			}
		}
		http.NotFound(w, r)
		return
	}
	if s.Down {
		http.Error(w, "down", 500)
		return
	}
	switch {
	case path == "/offline-data/manifest.json":
		s.Manifests++
		if s.Unavailable503 > 0 {
			s.Unavailable503--
			w.Header().Set("Retry-After", "1")
			http.Error(w, "building", 503)
			return
		}
		type shard struct {
			N     int    `json:"n"`
			Words int    `json:"words"`
			Bytes int    `json:"bytes"`
			Hash  string `json:"hash"`
			Path  string `json:"path"`
		}
		type di struct {
			Dict   dict.Dict `json:"dict"`
			Words  int       `json:"words"`
			Bytes  int       `json:"bytes"`
			Shards []shard   `json:"shards"`
		}
		var m struct {
			Dicts []di `json:"dicts"`
		}
		all := s.shards()
		for _, d := range dict.All {
			x := di{Dict: d, Shards: []shard{}}
			var nums []int
			for n := range all[d] {
				nums = append(nums, n)
			}
			sort.Ints(nums)
			for _, n := range nums {
				body := encode(all[d][n])
				z := gz(body)
				x.Shards = append(x.Shards, shard{N: n, Words: len(all[d][n]), Bytes: len(z), Hash: hash(body), Path: fmt.Sprintf("/offline-data/%s/%d.ndjson", d, n)})
				x.Words += len(all[d][n])
				x.Bytes += len(z)
			}
			m.Dicts = append(m.Dicts, x)
		}
		json.NewEncoder(w).Encode(m)
	case strings.HasPrefix(path, "/offline-data/"):
		s.Shards++
		parts := strings.Split(strings.TrimPrefix(path, "/offline-data/"), "/")
		n, err := strconv.Atoi(strings.TrimSuffix(parts[1], ".ndjson"))
		ws := s.shards()[dict.Dict(parts[0])][n]
		if err != nil || ws == nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Encoding", "gzip")
		w.Write(gz(encode(ws)))
	case path == "/api/search":
		s.Searches++
		var idx []search.Word
		for _, x := range s.words {
			idx = append(idx, search.Word{Dict: x.Dict, ID: x.ID, Text: x.Text})
		}
		d := dict.Dict(r.URL.Query().Get("dict"))
		json.NewEncoder(w).Encode(search.New(idx).Search(r.URL.Query().Get("q"), d))
	default:
		http.NotFound(w, r)
	}
}
