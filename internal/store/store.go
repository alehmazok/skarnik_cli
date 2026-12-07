package store

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/alehmazok/skarnik_cli/internal/dict"
	"github.com/alehmazok/skarnik_cli/internal/search"
)

// ShardSpan is the number of ids per shard: shard n holds ids in [n·ShardSpan, (n+1)·ShardSpan).
const ShardSpan = 10_000

// ManifestMaxAge is how long a saved manifest is trusted before it is read again (skarnik.app's apps check daily).
const ManifestMaxAge = 24 * time.Hour

// ErrOffline is returned when the data is not on disk and the network may not be used.
var ErrOffline = errors.New("няма злучэння і слова не спампавана")

// Store keeps shards on disk:
//
//	<dir>/manifest.json            the last manifest read, with the time it was read
//	<dir>/<dict>/<n>-<hash>.ndjson.gz   shards, exactly as skarnik.app served them
//	<dir>/<dict>/index.tsv         id<TAB>text of a complete dictionary, for local search
type Store struct {
	Dir     string
	Client  *Client
	Offline bool
	Now     func() time.Time

	mu       sync.Mutex
	manifest *Manifest
}

// New returns a store in dir.
func New(dir string, client *Client) *Store {
	return &Store{Dir: dir, Client: client, Now: time.Now}
}

// DefaultDir is SKARNIK_DATA_DIR, else the platform's per-user data folder.
func DefaultDir() (string, error) {
	if d := os.Getenv("SKARNIK_DATA_DIR"); d != "" {
		return d, nil
	}
	switch runtime.GOOS {
	case "windows":
		if d := os.Getenv("LOCALAPPDATA"); d != "" {
			return filepath.Join(d, "skarnik"), nil
		}
	case "darwin":
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, "Library", "Application Support", "skarnik"), nil
	}
	if d := os.Getenv("XDG_DATA_HOME"); d != "" {
		return filepath.Join(d, "skarnik"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "share", "skarnik"), nil
}

type savedManifest struct {
	FetchedAt time.Time `json:"fetchedAt"`
	Manifest
}

func (s *Store) manifestFile() string { return filepath.Join(s.Dir, "manifest.json") }

func (s *Store) readSavedManifest() (*savedManifest, error) {
	b, err := os.ReadFile(s.manifestFile())
	if err != nil {
		return nil, err
	}
	var m savedManifest
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

// Manifest returns the saved manifest while it is fresh, else reads it from skarnik.app (falling back to the
// saved one when that fails). With force it always asks skarnik.app. It returns nil when there is neither.
func (s *Store) Manifest(ctx context.Context, force bool) (*Manifest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.manifest != nil && !force {
		return s.manifest, nil
	}
	saved, _ := s.readSavedManifest()
	if !force && saved != nil && (s.Offline || s.Now().Sub(saved.FetchedAt) < ManifestMaxAge) {
		s.manifest = &saved.Manifest
		return s.manifest, nil
	}
	if s.Offline {
		return nil, ErrOffline
	}
	m, err := s.Client.FetchManifest(ctx)
	if err != nil {
		if saved != nil && !force {
			s.manifest = &saved.Manifest
			return s.manifest, nil
		}
		return nil, err
	}
	b, _ := json.Marshal(savedManifest{FetchedAt: s.Now().UTC(), Manifest: *m})
	if err := writeFile(s.manifestFile(), b); err != nil {
		return nil, err
	}
	s.manifest = m
	return m, nil
}

func (s *Store) dictDir(d dict.Dict) string { return filepath.Join(s.Dir, string(d)) }

// localShards maps shard number → file path and hash for the shards of d on disk.
func (s *Store) localShards(d dict.Dict) map[int]localShard {
	out := map[int]localShard{}
	entries, _ := os.ReadDir(s.dictDir(d))
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".ndjson.gz")
		if !ok {
			continue
		}
		num, hash, ok := strings.Cut(name, "-")
		n, err := strconv.Atoi(num)
		if !ok || err != nil {
			continue
		}
		out[n] = localShard{path: filepath.Join(s.dictDir(d), e.Name()), hash: hash}
	}
	return out
}

type localShard struct{ path, hash string }

func (s *Store) shardFile(d dict.Dict, n int, hash string) string {
	return filepath.Join(s.dictDir(d), fmt.Sprintf("%d-%s.ndjson.gz", n, hash))
}

// fetchShard downloads a shard, replaces any older copy and drops the dictionary's search index.
func (s *Store) fetchShard(ctx context.Context, d dict.Dict, info ShardInfo) (string, error) {
	gz, err := s.Client.FetchShard(ctx, info.Path)
	if err != nil {
		return "", err
	}
	if _, err := gzip.NewReader(bytes.NewReader(gz)); err != nil {
		return "", fmt.Errorf("%s: %w", info.Path, err)
	}
	old := s.localShards(d)[info.N]
	path := s.shardFile(d, info.N, info.Hash)
	if err := writeFile(path, gz); err != nil {
		return "", err
	}
	if old.path != "" && old.path != path {
		os.Remove(old.path)
	}
	os.Remove(s.indexFile(d))
	return path, nil
}

// Word finds one article: the shard on disk (refreshed when the manifest has a newer one), else the shard
// from skarnik.app, which is then kept. Only when skarnik.app cannot be reached does it ask the admin API.
func (s *Store) Word(ctx context.Context, d dict.Dict, id int) (*Entry, error) {
	n := id / ShardSpan
	local, haveLocal := s.localShards(d)[n]
	m, _ := s.Manifest(ctx, false)
	var info *ShardInfo
	di := m.Dict(d)
	if di != nil {
		for i := range di.Shards {
			if di.Shards[i].N == n {
				info = &di.Shards[i]
			}
		}
	}
	path := local.path
	if info != nil && (!haveLocal || local.hash != info.Hash) && !s.Offline {
		if p, err := s.fetchShard(ctx, d, *info); err == nil {
			path = p
		}
	}
	if path != "" {
		e, err := findInShard(path, d, id)
		if err == nil || (errors.Is(err, ErrNotFound) && di != nil) {
			return e, err
		}
	}
	if di != nil && info == nil {
		return nil, ErrNotFound
	}
	if s.Offline {
		return nil, ErrOffline
	}
	return s.Client.AdminWord(ctx, d, id)
}

func openShard(path string) (*bufio.Scanner, func(), error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	zr, err := gzip.NewReader(f)
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	sc := bufio.NewScanner(zr)
	sc.Buffer(make([]byte, 0, 256*1024), 16*1024*1024)
	return sc, func() { zr.Close(); f.Close() }, nil
}

type shardLine struct {
	ID         int     `json:"id"`
	Text       string  `json:"text"`
	Stress     *string `json:"stress"`
	HTML       string  `json:"html"`
	RedirectTo *Ref    `json:"redirectTo"`
}

func findInShard(path string, d dict.Dict, id int) (*Entry, error) {
	sc, done, err := openShard(path)
	if err != nil {
		return nil, err
	}
	defer done()
	prefix := []byte(fmt.Sprintf(`{"id":%d,`, id))
	for sc.Scan() {
		if !bytes.HasPrefix(sc.Bytes(), prefix) {
			continue
		}
		var l shardLine
		if err := json.Unmarshal(sc.Bytes(), &l); err != nil {
			return nil, err
		}
		e := &Entry{Dict: d, ID: l.ID, Text: l.Text, HTML: l.HTML, RedirectTo: l.RedirectTo}
		if l.Stress != nil {
			e.Stress = *l.Stress
		}
		return e, nil
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return nil, ErrNotFound
}

// DictStatus says how much of a dictionary is on disk.
type DictStatus struct {
	Dict        dict.Dict `json:"dict"`
	Shards      int       `json:"shards"`
	LocalShards int       `json:"localShards"`
	// Outdated counts local shards whose hash differs from the manifest.
	Outdated   int   `json:"outdated"`
	Words      int   `json:"words"`
	Bytes      int64 `json:"bytes"`
	LocalBytes int64 `json:"localBytes"`
}

// Complete is true when every shard is on disk (possibly outdated).
func (st DictStatus) Complete() bool { return st.Shards > 0 && st.LocalShards >= st.Shards }

// Status reports each dictionary against the manifest (or only what is on disk when there is none).
func (s *Store) Status(ctx context.Context) ([]DictStatus, error) {
	m, err := s.Manifest(ctx, false)
	var out []DictStatus
	for _, d := range dict.All {
		local := s.localShards(d)
		st := DictStatus{Dict: d, LocalShards: len(local)}
		for _, l := range local {
			if fi, err := os.Stat(l.path); err == nil {
				st.LocalBytes += fi.Size()
			}
		}
		if di := m.Dict(d); di != nil {
			st.Shards, st.Words, st.Bytes = len(di.Shards), di.Words, di.Bytes
			st.LocalShards = 0
			for _, sh := range di.Shards {
				if l, ok := local[sh.N]; ok {
					st.LocalShards++
					if l.hash != sh.Hash {
						st.Outdated++
					}
				}
			}
		}
		out = append(out, st)
	}
	return out, err
}

// Progress is told about each shard as it lands.
type Progress func(d dict.Dict, done, total int, bytes int64)

// Download fetches every missing or outdated shard of dicts, four at a time.
func (s *Store) Download(ctx context.Context, dicts []dict.Dict, progress Progress) error {
	if s.Offline {
		return ErrOffline
	}
	m, err := s.Manifest(ctx, true)
	if err != nil {
		return err
	}
	for _, d := range dicts {
		di := m.Dict(d)
		if di == nil {
			return fmt.Errorf("на skarnik.app няма слоўніка %s", d)
		}
		local := s.localShards(d)
		var todo []ShardInfo
		for _, sh := range di.Shards {
			if l, ok := local[sh.N]; !ok || l.hash != sh.Hash {
				todo = append(todo, sh)
			}
		}
		if err := s.fetchAll(ctx, d, todo, progress); err != nil {
			return err
		}
		if _, err := s.buildIndex(d); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) fetchAll(ctx context.Context, d dict.Dict, todo []ShardInfo, progress Progress) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	jobs := make(chan ShardInfo)
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		firstErr error
		done     int
		bytes    int64
	)
	if progress != nil {
		progress(d, 0, len(todo), 0)
	}
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for sh := range jobs {
				_, err := s.fetchShard(ctx, d, sh)
				mu.Lock()
				if err != nil && firstErr == nil {
					firstErr = err
					cancel()
				}
				if err == nil {
					done++
					bytes += sh.Bytes
					if progress != nil {
						progress(d, done, len(todo), bytes)
					}
				}
				mu.Unlock()
			}
		}()
	}
	for _, sh := range todo {
		select {
		case jobs <- sh:
		case <-ctx.Done():
		}
	}
	close(jobs)
	wg.Wait()
	if firstErr != nil {
		return firstErr
	}
	return ctx.Err()
}

// Update refreshes the shards of every dictionary that is fully on disk and of any shard kept from lookups.
func (s *Store) Update(ctx context.Context, progress Progress) (updated int, err error) {
	if s.Offline {
		return 0, ErrOffline
	}
	m, err := s.Manifest(ctx, true)
	if err != nil {
		return 0, err
	}
	for _, d := range dict.All {
		di := m.Dict(d)
		local := s.localShards(d)
		if di == nil || len(local) == 0 {
			continue
		}
		var todo []ShardInfo
		for _, sh := range di.Shards {
			if l, ok := local[sh.N]; ok && l.hash != sh.Hash {
				todo = append(todo, sh)
			}
		}
		if err := s.fetchAll(ctx, d, todo, progress); err != nil {
			return updated, err
		}
		updated += len(todo)
	}
	return updated, nil
}

// Remove deletes the data of dicts. Removing every dictionary also removes the saved manifest.
func (s *Store) Remove(dicts []dict.Dict) error {
	for _, d := range dicts {
		if err := os.RemoveAll(s.dictDir(d)); err != nil {
			return err
		}
	}
	if len(dicts) == len(dict.All) {
		os.Remove(s.manifestFile())
	}
	return nil
}

func (s *Store) indexFile(d dict.Dict) string { return filepath.Join(s.dictDir(d), "index.tsv") }

// buildIndex writes id<TAB>text of every word of a complete dictionary.
func (s *Store) buildIndex(d dict.Dict) ([]search.Word, error) {
	local := s.localShards(d)
	nums := make([]int, 0, len(local))
	for n := range local {
		nums = append(nums, n)
	}
	sort.Ints(nums)
	var words []search.Word
	var buf bytes.Buffer
	for _, n := range nums {
		sc, done, err := openShard(local[n].path)
		if err != nil {
			return nil, err
		}
		for sc.Scan() {
			var l struct {
				ID   int    `json:"id"`
				Text string `json:"text"`
			}
			if err := json.Unmarshal(sc.Bytes(), &l); err != nil {
				done()
				return nil, err
			}
			text := strings.NewReplacer("\t", " ", "\n", " ", "\r", " ").Replace(l.Text)
			words = append(words, search.Word{Dict: d, ID: l.ID, Text: text})
			fmt.Fprintf(&buf, "%d\t%s\n", l.ID, text)
		}
		err = sc.Err()
		done()
		if err != nil {
			return nil, err
		}
	}
	return words, writeFile(s.indexFile(d), buf.Bytes())
}

func (s *Store) readIndex(d dict.Dict) ([]search.Word, error) {
	f, err := os.Open(s.indexFile(d))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var words []search.Word
	r := bufio.NewReaderSize(f, 1<<16)
	for {
		line, err := r.ReadString('\n')
		if idStr, text, ok := strings.Cut(strings.TrimSuffix(line, "\n"), "\t"); ok {
			if id, e := strconv.Atoi(idStr); e == nil {
				words = append(words, search.Word{Dict: d, ID: id, Text: text})
			}
		}
		if err == io.EOF {
			return words, nil
		}
		if err != nil {
			return nil, err
		}
	}
}

// LocalEngine builds a search engine over the dictionaries that are fully on disk. all is true when that is
// every dictionary: only then does it find the same words as skarnik.app (equal words are ordered across
// dictionaries). It returns nil when no dictionary is on disk.
func (s *Store) LocalEngine(ctx context.Context) (engine *search.Engine, all bool, err error) {
	sts, _ := s.Status(ctx)
	var words []search.Word
	complete := 0
	for _, st := range sts {
		if !st.Complete() {
			continue
		}
		w, err := s.readIndex(st.Dict)
		if err != nil {
			if w, err = s.buildIndex(st.Dict); err != nil {
				return nil, false, err
			}
		}
		words = append(words, w...)
		complete++
	}
	if complete == 0 {
		return nil, false, nil
	}
	return search.New(words), complete == len(dict.All), nil
}

// writeFile writes atomically through a temporary file.
func writeFile(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), path)
}
