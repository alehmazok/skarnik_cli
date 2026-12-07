package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/alehmazok/skarnik_cli/internal/dict"
	"github.com/alehmazok/skarnik_cli/internal/fakesite"
)

var words = []fakesite.Word{
	{Dict: dict.RusBel, ID: 19732, Text: "дом", HTML: `<font color="#831b03">дом</font>`},
	{Dict: dict.RusBel, ID: 20012, Text: "доплатной", HTML: `<a href="/r/rusbel/20013">Смотри здесь.</a>`, RedirectTo: "rusbel/20013"},
	{Dict: dict.RusBel, ID: 20013, Text: "доплатный", HTML: "даплатны"},
	{Dict: dict.BelRus, ID: 27976, Text: "дом", HTML: "дом — дом"},
	{Dict: dict.TSBM, ID: 20762, Text: "дом", Stress: "до́м", HTML: "Будынак."},
	{Dict: dict.TSBM, ID: 90456, Text: "хата", HTML: "Жылая пабудова."},
}

func newStore(t *testing.T, site *fakesite.Site) *Store {
	t.Helper()
	c := NewClient("test")
	c.BaseURL, c.AdminURL = site.URL, site.URL
	c.sleep = func(time.Duration) {}
	return New(t.TempDir(), c)
}

func TestWordFetchesAndKeepsShard(t *testing.T) {
	site := fakesite.New(words)
	defer site.Close()
	s := newStore(t, site)
	ctx := context.Background()

	e, err := s.Word(ctx, dict.TSBM, 20762)
	if err != nil || e.Text != "дом" || e.Stress != "до́м" || e.HTML != "Будынак." {
		t.Fatalf("%+v %v", e, err)
	}
	if site.Shards != 1 || site.Manifests != 1 {
		t.Fatalf("shards %d manifests %d", site.Shards, site.Manifests)
	}
	// The same shard is now on disk: no more requests, also in a new process.
	s2 := New(s.Dir, s.Client)
	s2.Offline = true
	if _, err := s2.Word(ctx, dict.TSBM, 20762); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Word(ctx, dict.TSBM, 20762); err != nil || site.Shards != 1 {
		t.Fatalf("refetched: %d %v", site.Shards, err)
	}
	if site.Admin != 0 {
		t.Fatal("admin API used")
	}
}

func TestWordRefreshesChangedShardAfterADay(t *testing.T) {
	site := fakesite.New(words)
	defer site.Close()
	s := newStore(t, site)
	ctx := context.Background()
	now := time.Now()
	s.Now = func() time.Time { return now }
	if _, err := s.Word(ctx, dict.BelRus, 27976); err != nil {
		t.Fatal(err)
	}
	changed := append([]fakesite.Word(nil), words...)
	changed[3].HTML = "дом — новы"
	site.SetWords(changed)

	s = New(s.Dir, s.Client)
	s.Now = func() time.Time { return now.Add(time.Hour) }
	if e, _ := s.Word(ctx, dict.BelRus, 27976); e.HTML != "дом — дом" {
		t.Fatalf("manifest re-read too early: %q", e.HTML)
	}
	s = New(s.Dir, s.Client)
	s.Now = func() time.Time { return now.Add(25 * time.Hour) }
	if e, _ := s.Word(ctx, dict.BelRus, 27976); e.HTML != "дом — новы" {
		t.Fatalf("not refreshed: %q", e.HTML)
	}
	if n := len(s.localShards(dict.BelRus)); n != 1 {
		t.Fatalf("old shard kept: %d files", n)
	}
}

func TestWordMissing(t *testing.T) {
	site := fakesite.New(words)
	defer site.Close()
	s := newStore(t, site)
	ctx := context.Background()
	if _, err := s.Word(ctx, dict.TSBM, 20763); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := s.Word(ctx, dict.TSBM, 555555); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if site.Admin != 0 {
		t.Fatal("admin API asked about a word skarnik.app does not have")
	}
}

func TestWordFallsBackToAdminAPI(t *testing.T) {
	site := fakesite.New(words)
	defer site.Close()
	site.Down = true
	s := newStore(t, site)
	e, err := s.Word(context.Background(), dict.RusBel, 20012)
	if err != nil || e.Text != "доплатной" || e.RedirectTo == nil || *e.RedirectTo != (Ref{dict.RusBel, 20013}) {
		t.Fatalf("%+v %v", e, err)
	}
	if site.Admin != 1 {
		t.Fatal(site.Admin)
	}
}

func TestOfflineWithoutData(t *testing.T) {
	site := fakesite.New(words)
	defer site.Close()
	s := newStore(t, site)
	s.Offline = true
	if _, err := s.Word(context.Background(), dict.TSBM, 20762); !errors.Is(err, ErrOffline) {
		t.Fatal(err)
	}
	if site.Manifests+site.Shards+site.Admin != 0 {
		t.Fatal("network used offline")
	}
}

func TestManifestWaitsOut503(t *testing.T) {
	site := fakesite.New(words)
	defer site.Close()
	site.Unavailable503 = 2
	s := newStore(t, site)
	waits := 0
	s.Client.Wait = func(d time.Duration) {
		waits++
		if d != time.Second {
			t.Errorf("wait %v", d)
		}
	}
	if _, err := s.Manifest(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if waits != 2 || site.Manifests != 3 {
		t.Fatalf("waits %d manifests %d", waits, site.Manifests)
	}
}

func TestDownloadStatusSearchUpdateRemove(t *testing.T) {
	site := fakesite.New(words)
	defer site.Close()
	s := newStore(t, site)
	ctx := context.Background()

	if e, all, _ := s.LocalEngine(ctx); e != nil || all {
		t.Fatal("engine without data")
	}
	if err := s.Download(ctx, []dict.Dict{dict.TSBM}, nil); err != nil {
		t.Fatal(err)
	}
	e, all, err := s.LocalEngine(ctx)
	if err != nil || e == nil || all || e.Size() != 2 {
		t.Fatalf("partial engine: %v %v %v", e, all, err)
	}
	var done []int
	if err := s.Download(ctx, dict.All, func(_ dict.Dict, d, _ int, _ int64) { done = append(done, d) }); err != nil {
		t.Fatal(err)
	}
	sts, _ := s.Status(ctx)
	for _, st := range sts {
		if !st.Complete() || st.Outdated != 0 {
			t.Fatalf("%+v", st)
		}
	}
	e, all, _ = s.LocalEngine(ctx)
	if !all || e.Size() != len(words) {
		t.Fatalf("all %v size %d", all, e.Size())
	}
	if r := e.Search("дом", ""); len(r.Words) != 3 {
		t.Fatalf("%+v", r)
	}

	changed := append([]fakesite.Word(nil), words...)
	changed[5].HTML = "Новае."
	site.SetWords(changed)
	before := site.Shards
	n, err := s.Update(ctx, nil)
	if err != nil || n != 1 || site.Shards != before+1 {
		t.Fatalf("updated %d, %v, shards %d", n, err, site.Shards-before)
	}
	if w, _ := s.Word(ctx, dict.TSBM, 90456); w.HTML != "Новае." {
		t.Fatal(w.HTML)
	}

	if err := s.Remove([]dict.Dict{dict.TSBM}); err != nil {
		t.Fatal(err)
	}
	sts, _ = s.Status(ctx)
	if sts[2].LocalShards != 0 || !sts[0].Complete() {
		t.Fatalf("%+v", sts)
	}
}

func TestParseRef(t *testing.T) {
	for in, want := range map[string]*Ref{
		"/tsbm/20127":                             {dict.TSBM, 20127},
		"tsbm/20127":                              {dict.TSBM, 20127},
		"https://skarnik.app/r/belrus/27890":      {dict.BelRus, 27890},
		"https://skarnik.app/r/belrus/027890?x=1": {dict.BelRus, 27890},
		"BelRus/5/":                               {dict.BelRus, 5},
		"дом":                                     nil,
		"tsbm/0":                                  nil,
		"foo/12":                                  nil,
	} {
		got := ParseRef(in)
		if (got == nil) != (want == nil) || (got != nil && *got != *want) {
			t.Errorf("%s: %v", in, got)
		}
	}
}
