package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/alehmazok/skarnik_cli/internal/dict"
	"github.com/alehmazok/skarnik_cli/internal/fakesite"
	"github.com/alehmazok/skarnik_cli/internal/store"
)

var words = []fakesite.Word{
	{Dict: dict.RusBel, ID: 19732, Text: "дом", HTML: `<i>1)</i> <font color="#831b03">дом</font>, <i><font color="#008000">муж.</font></i>`},
	{Dict: dict.RusBel, ID: 19733, Text: "дома", HTML: "дома"},
	{Dict: dict.RusBel, ID: 20012, Text: "доплатной", HTML: `Слово доплатной? <a href="/r/rusbel/20013">Смотри здесь.</a>`, RedirectTo: "rusbel/20013"},
	{Dict: dict.RusBel, ID: 20013, Text: "доплатный", HTML: "даплатны"},
	{Dict: dict.RusBel, ID: 107108, Text: "здравствуйте", HTML: "добры дзень"},
	{Dict: dict.BelRus, ID: 27976, Text: "дом", HTML: "дом — дом"},
	{Dict: dict.TSBM, ID: 20762, Text: "дом", Stress: "до́м", HTML: "Будынак.<br>Цагляны дом."},
}

type run struct {
	out, err string
	code     int
}

func newApp(t *testing.T, site *fakesite.Site, dir, stdin string) (*App, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	t.Setenv("NO_COLOR", "")
	t.Setenv("CLICOLOR_FORCE", "")
	var out, errb bytes.Buffer
	app := &App{
		Version: "test",
		Stdin:   strings.NewReader(stdin),
		Stdout:  &out,
		Stderr:  &errb,
		NewStore: func() (*store.Store, error) {
			c := store.NewClient("test")
			c.BaseURL, c.AdminURL = site.URL, site.URL
			return store.New(dir, c), nil
		},
	}
	return app, &out, &errb
}

func exec(t *testing.T, site *fakesite.Site, dir string, args ...string) run {
	t.Helper()
	app, out, errb := newApp(t, site, dir, "")
	code := app.Run(context.Background(), args)
	return run{out.String(), errb.String(), code}
}

func TestLookupShowsEveryDictionary(t *testing.T) {
	site := fakesite.New(words)
	defer site.Close()
	r := exec(t, site, t.TempDir(), "дом")
	if r.code != 0 {
		t.Fatalf("%d %s", r.code, r.err)
	}
	want := `дом  Руска-беларускі
  1) дом, муж.
  https://skarnik.app/r/rusbel/19732

дом  Беларуска-рускі
  дом — дом
  https://skarnik.app/r/belrus/27976

до́м  Тлумачальны
  Будынак.
  Цагляны дом.
  https://skarnik.app/r/tsbm/20762

Яшчэ: дома
`
	if r.out != want {
		t.Fatalf("got:\n%s\nwant:\n%s", r.out, want)
	}
	if strings.Contains(r.out, "\x1b[") {
		t.Fatal("colour in a pipe")
	}
}

func TestLookupDictFilterAndRedirect(t *testing.T) {
	site := fakesite.New(words)
	defer site.Close()
	r := exec(t, site, t.TempDir(), "доплатной", "-d", "рб")
	if r.code != 0 || !strings.HasPrefix(r.out, "доплатный  Руска-беларускі\n  даплатны\n") {
		t.Fatalf("%d %q %s", r.code, r.out, r.err)
	}
}

func TestLookupClosestWhenNoExactMatch(t *testing.T) {
	site := fakesite.New(words)
	defer site.Close()
	r := exec(t, site, t.TempDir(), "--json", "дмо")
	var res lookupResult
	if err := json.Unmarshal([]byte(r.out), &res); err != nil {
		t.Fatal(err, r.out)
	}
	if res.Exact || len(res.Articles) != 1 || res.Articles[0].Text != "дом" || res.Articles[0].Translation != "1) дом, муж." {
		t.Fatalf("%+v", res)
	}
}

func TestPrepositionFallbackCountsAsExact(t *testing.T) {
	site := fakesite.New(words)
	defer site.Close()
	r := exec(t, site, t.TempDir(), "-j", "вздравствуйте")
	var res lookupResult
	json.Unmarshal([]byte(r.out), &res)
	if !res.Exact || !res.UsedPrepositionFallback || res.Articles[0].ID != 107108 {
		t.Fatalf("%s", r.out)
	}
}

func TestNotFoundAndUsage(t *testing.T) {
	site := fakesite.New(words)
	defer site.Close()
	dir := t.TempDir()
	if r := exec(t, site, dir, "йй"); r.code != 1 || !strings.Contains(r.err, "не знойдзена") {
		t.Fatalf("%+v", r)
	}
	if r := exec(t, site, dir, "--bogus"); r.code != 2 {
		t.Fatalf("%+v", r)
	}
	if r := exec(t, site, dir, "-d", "xx", "дом"); r.code != 2 {
		t.Fatalf("%+v", r)
	}
	if r := exec(t, site, dir, "show", "tsbm/1"); r.code != 1 {
		t.Fatalf("%+v", r)
	}
}

func TestShowAndSearch(t *testing.T) {
	site := fakesite.New(words)
	defer site.Close()
	dir := t.TempDir()
	for _, args := range [][]string{{"show", "tsbm/20762"}, {"show", "tsbm", "20762"}, {"https://skarnik.app/r/tsbm/20762"}} {
		if r := exec(t, site, dir, args...); r.code != 0 || !strings.HasPrefix(r.out, "до́м  Тлумачальны") {
			t.Fatalf("%v: %+v", args, r)
		}
	}
	r := exec(t, site, dir, "search", "дом")
	if r.code != 0 || strings.Count(r.out, "\n") != 4 || !strings.Contains(r.out, "дома  rusbel 19733") {
		t.Fatalf("%q", r.out)
	}
}

func TestDownloadThenOffline(t *testing.T) {
	site := fakesite.New(words)
	defer site.Close()
	dir := t.TempDir()
	if r := exec(t, site, dir, "--offline", "дом"); r.code != 1 {
		t.Fatalf("offline without data: %+v", r)
	}
	if r := exec(t, site, dir, "download"); r.code != 0 || !strings.Contains(r.out, "Гатова") {
		t.Fatalf("%+v", r)
	}
	searches := site.Searches
	site.Down = true
	if r := exec(t, site, dir, "--offline", "дом"); r.code != 0 || !strings.Contains(r.out, "Будынак.") {
		t.Fatalf("%+v", r)
	}
	if r := exec(t, site, dir, "дом"); r.code != 0 || site.Searches != searches {
		t.Fatalf("searched online with every dictionary on disk: %+v", r)
	}
	if r := exec(t, site, dir, "status"); !strings.Contains(r.out, "Тлумачальны      спампаваны") {
		t.Fatalf("%q", r.out)
	}
	if r := exec(t, site, dir, "remove", "tsbm"); r.code != 0 {
		t.Fatalf("%+v", r)
	}
}

func TestStdinLines(t *testing.T) {
	site := fakesite.New(words)
	defer site.Close()
	app, out, _ := newApp(t, site, t.TempDir(), "дома\n\nхата\n")
	if code := app.Run(context.Background(), nil); code != 0 {
		t.Fatal(code)
	}
	if !strings.HasPrefix(out.String(), "дома  Руска-беларускі") {
		t.Fatalf("%q", out.String())
	}
}

func TestColourOnTerminal(t *testing.T) {
	site := fakesite.New(words)
	defer site.Close()
	app, out, _ := newApp(t, site, t.TempDir(), "")
	app.StdoutTTY = true
	app.Run(context.Background(), []string{"-d", "rusbel", "дом"})
	if !strings.Contains(out.String(), "\x1b[1;31mдом\x1b[0m") {
		t.Fatalf("%q", out.String())
	}
}
