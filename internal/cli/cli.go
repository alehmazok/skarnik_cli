// Package cli is the skarnik command: argument handling, lookups and output.
package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"

	"github.com/alehmazok/skarnik_cli/internal/dict"
	"github.com/alehmazok/skarnik_cli/internal/render"
	"github.com/alehmazok/skarnik_cli/internal/search"
	"github.com/alehmazok/skarnik_cli/internal/store"
)

// SiteURL is where an article can be opened and shared.
const SiteURL = "https://skarnik.app"

const maxRedirects = 3
const moreLimit = 12

// App holds everything a command needs, so tests can swap the terminal and the network.
type App struct {
	Version string
	Stdin   io.Reader
	Stdout  io.Writer
	Stderr  io.Writer
	// StdinTTY, StdoutTTY and StderrTTY say whether each stream is an interactive terminal.
	StdinTTY, StdoutTTY, StderrTTY bool
	// NewStore opens the data store (called once per run).
	NewStore func() (*store.Store, error)

	opts  options
	color bool
	store *store.Store
	// engine is the local search, built once per run.
	engine    *search.Engine
	engineAll bool
	engineSet bool
}

// Run executes the command line and returns the exit code.
func (a *App) Run(ctx context.Context, argv []string) int {
	err := a.run(ctx, argv)
	switch {
	case err == nil:
		return 0
	case errors.As(err, new(errUsage)):
		fmt.Fprintln(a.Stderr, "skarnik:", err)
		return 2
	case errors.Is(err, errNothingFound):
		return 1
	case errors.Is(err, context.Canceled):
		return 130
	default:
		fmt.Fprintln(a.Stderr, "skarnik:", err)
		return 1
	}
}

var errNothingFound = errors.New("nothing found")

func (a *App) run(ctx context.Context, argv []string) error {
	o, err := parseArgs(argv)
	if err != nil {
		return err
	}
	a.opts = o
	a.color = a.StdoutTTY && !o.noColor && !o.json && os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb"
	if os.Getenv("CLICOLOR_FORCE") != "" && os.Getenv("CLICOLOR_FORCE") != "0" && !o.noColor && !o.json {
		a.color = true
	}
	if o.help {
		fmt.Fprint(a.Stdout, helpText)
		return nil
	}
	if o.version {
		fmt.Fprintln(a.Stdout, "skarnik", a.Version)
		return nil
	}
	if a.store, err = a.NewStore(); err != nil {
		return err
	}
	a.store.Offline = o.offline

	args := o.args
	if len(args) == 0 {
		return a.interactive(ctx)
	}
	switch args[0] {
	case "search":
		return a.cmdSearch(ctx, strings.Join(args[1:], " "))
	case "show":
		return a.cmdShow(ctx, args[1:])
	case "download":
		return a.cmdDownload(ctx, args[1:])
	case "update":
		return a.cmdUpdate(ctx)
	case "status":
		return a.cmdStatus(ctx)
	case "remove":
		return a.cmdRemove(ctx, args[1:])
	case "help":
		fmt.Fprint(a.Stdout, helpText)
		return nil
	case "version":
		fmt.Fprintln(a.Stdout, "skarnik", a.Version)
		return nil
	}
	return a.lookup(ctx, strings.Join(args, " "))
}

// interactive reads one query per line: with a prompt on a terminal, silently from a pipe.
func (a *App) interactive(ctx context.Context) error {
	if a.StdinTTY {
		fmt.Fprintln(a.Stderr, a.style(render.Style{Role: render.Muted}, "Увядзіце слова. Пусты радок або Ctrl+D — выхад."))
	}
	sc := bufio.NewScanner(a.Stdin)
	found := false
	for {
		if a.StdinTTY {
			fmt.Fprint(a.Stderr, a.style(render.Style{Bold: true}, "скарнік› "))
		}
		if !sc.Scan() {
			if a.StdinTTY {
				fmt.Fprintln(a.Stderr)
			}
			break
		}
		q := strings.TrimSpace(sc.Text())
		if q == "" {
			if a.StdinTTY {
				break
			}
			continue
		}
		err := a.lookup(ctx, q)
		switch {
		case err == nil:
			found = true
		case errors.Is(err, errNothingFound):
		case errors.Is(err, context.Canceled):
			return err
		default:
			fmt.Fprintln(a.Stderr, "skarnik:", err)
		}
		if a.StdinTTY {
			fmt.Fprintln(a.Stdout)
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	if !found && !a.StdinTTY {
		return errNothingFound
	}
	return nil
}

// find runs the search: on disk when every dictionary is there, else on skarnik.app, else on whatever is on
// disk.
func (a *App) find(ctx context.Context, q string) (search.Result, error) {
	if !a.engineSet {
		var err error
		if a.engine, a.engineAll, err = a.store.LocalEngine(ctx); err != nil {
			return search.Result{}, err
		}
		a.engineSet = true
	}
	engine, all := a.engine, a.engineAll
	if engine != nil && (all || a.opts.offline) {
		return engine.Search(q, a.opts.dict), nil
	}
	if a.opts.offline {
		return search.Result{}, errors.New("пошук без інтэрнэту працуе пасля skarnik download")
	}
	r, err := a.store.Client.Search(ctx, q, a.opts.dict)
	if err != nil && engine != nil {
		return engine.Search(q, a.opts.dict), nil
	}
	if err != nil {
		return r, fmt.Errorf("пошук на skarnik.app не ўдаўся: %w", err)
	}
	return r, nil
}

// Article is an entry ready for output.
type Article struct {
	store.Entry
	// Translation is the article as plain text.
	Translation string `json:"translation"`
	URL         string `json:"url"`
	// RedirectedFrom is the alias that was asked for, when the article was reached through it.
	RedirectedFrom *store.Ref `json:"redirectedFrom,omitempty"`
}

func articleURL(d dict.Dict, id int) string { return fmt.Sprintf("%s/r/%s/%d", SiteURL, d, id) }

// article fetches an entry and follows its redirects.
func (a *App) article(ctx context.Context, ref store.Ref) (*Article, error) {
	var from *store.Ref
	for range maxRedirects + 1 {
		e, err := a.store.Word(ctx, ref.Dict, ref.ID)
		if err != nil {
			return nil, err
		}
		if e.RedirectTo == nil || *e.RedirectTo == ref {
			return &Article{Entry: *e, Translation: render.PlainText(e.HTML), URL: articleURL(e.Dict, e.ID), RedirectedFrom: from}, nil
		}
		if from == nil {
			r := ref
			from = &r
		}
		ref = *e.RedirectTo
	}
	return nil, fmt.Errorf("занадта шмат перанакіраванняў з %s/%d", from.Dict, from.ID)
}

// articles fetches several entries at once, keeping their order and dropping repeats after redirects.
func (a *App) articles(ctx context.Context, refs []store.Ref) ([]*Article, error) {
	out := make([]*Article, len(refs))
	errs := make([]error, len(refs))
	var wg sync.WaitGroup
	for i, r := range refs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out[i], errs[i] = a.article(ctx, r)
		}()
	}
	wg.Wait()
	seen := map[store.Ref]bool{}
	var result []*Article
	for i, art := range out {
		if errs[i] != nil {
			if errors.Is(errs[i], store.ErrNotFound) {
				continue
			}
			return nil, errs[i]
		}
		key := store.Ref{Dict: art.Dict, ID: art.ID}
		if seen[key] {
			continue
		}
		seen[key] = true
		result = append(result, art)
	}
	return result, nil
}

func sameWord(a, b string) bool {
	a, b = strings.ToLower(strings.TrimSpace(a)), strings.ToLower(strings.TrimSpace(b))
	return a == b || search.ApplySubstitutions(a) == search.ApplySubstitutions(b)
}

// lookupResult is the JSON of a lookup.
type lookupResult struct {
	Query string `json:"query"`
	// Exact is false when no headword equals the query and the closest one is shown instead.
	Exact                   bool          `json:"exact"`
	UsedPrepositionFallback bool          `json:"usedPrepositionFallback"`
	Articles                []*Article    `json:"articles"`
	More                    []search.Word `json:"more"`
}

func (a *App) lookup(ctx context.Context, q string) error {
	if ref := store.ParseRef(q); ref != nil && strings.Contains(q, "/") {
		return a.showRef(ctx, *ref)
	}
	r, err := a.find(ctx, q)
	if err != nil {
		return err
	}
	res := lookupResult{Query: q, Exact: true, UsedPrepositionFallback: r.UsedPrepositionFallback, Articles: []*Article{}, More: []search.Word{}}
	asked := q
	if r.UsedPrepositionFallback {
		if stripped, ok := search.StripGluedPrefix(strings.ToLower(strings.TrimSpace(q))); ok {
			asked = stripped
		}
	}
	var refs []store.Ref
	var rest []search.Word
	for _, w := range r.Words {
		if sameWord(w.Text, asked) {
			refs = append(refs, store.Ref{Dict: w.Dict, ID: w.ID})
		} else {
			rest = append(rest, w)
		}
	}
	if len(refs) == 0 && len(rest) > 0 {
		res.Exact = false
		refs = []store.Ref{{Dict: rest[0].Dict, ID: rest[0].ID}}
		rest = rest[1:]
	}
	if res.Articles, err = a.articles(ctx, refs); err != nil {
		return err
	}
	if res.Articles == nil {
		res.Articles = []*Article{}
	}
	if len(rest) > moreLimit {
		rest = rest[:moreLimit]
	}
	if rest != nil {
		res.More = rest
	}
	if a.opts.json {
		if err := a.writeJSON(res); err != nil {
			return err
		}
	} else {
		a.printLookup(res)
	}
	if len(res.Articles) == 0 {
		return errNothingFound
	}
	return nil
}

func (a *App) printLookup(res lookupResult) {
	if len(res.Articles) == 0 {
		fmt.Fprintf(a.Stderr, "Слова «%s» не знойдзена.\n", res.Query)
		return
	}
	if !res.Exact {
		fmt.Fprintf(a.Stdout, "%s\n\n", a.style(render.Style{Role: render.Muted}, fmt.Sprintf("Слова «%s» няма. Бліжэйшае:", res.Query)))
	}
	for i, art := range res.Articles {
		if i > 0 {
			fmt.Fprintln(a.Stdout)
		}
		a.printArticle(art)
	}
	if len(res.More) > 0 {
		names := make([]string, len(res.More))
		for i, w := range res.More {
			names[i] = w.Text
		}
		fmt.Fprintf(a.Stdout, "\n%s %s\n", a.style(render.Style{Role: render.Muted}, "Яшчэ:"), strings.Join(uniq(names), ", "))
	}
}

func uniq(s []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, x := range s {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}

func (a *App) printArticle(art *Article) {
	head := art.Text
	if art.Stress != "" {
		head = art.Stress
	}
	fmt.Fprintf(a.Stdout, "%s  %s\n", a.style(render.Style{Bold: true}, head), a.style(render.Style{Role: render.Muted}, art.Dict.Label()))
	for _, l := range render.Parse(art.HTML) {
		fmt.Fprintf(a.Stdout, "  %s\n", render.ANSI(l, a.color))
	}
	fmt.Fprintln(a.Stdout, a.style(render.Style{Role: render.Muted}, "  "+art.URL))
}

func (a *App) style(st render.Style, s string) string {
	if !a.color {
		return s
	}
	return render.ANSI(render.Line{{Text: s, Style: st}}, true)
}

func (a *App) writeJSON(v any) error {
	enc := json.NewEncoder(a.Stdout)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func (a *App) cmdSearch(ctx context.Context, q string) error {
	if strings.TrimSpace(q) == "" {
		return errUsage{"skarnik search <запыт>"}
	}
	r, err := a.find(ctx, q)
	if err != nil {
		return err
	}
	if a.opts.json {
		return a.writeJSON(r)
	}
	if len(r.Words) == 0 {
		fmt.Fprintf(a.Stderr, "Па запыце «%s» нічога не знойдзена.\n", q)
		return errNothingFound
	}
	width := 0
	for _, w := range r.Words {
		width = max(width, len([]rune(w.Text)))
	}
	for _, w := range r.Words {
		pad := strings.Repeat(" ", width-len([]rune(w.Text)))
		fmt.Fprintf(a.Stdout, "%s%s  %s  %s\n", a.style(render.Style{Bold: true}, w.Text), pad,
			a.style(render.Style{Role: render.Muted}, fmt.Sprintf("%-6s %d", w.Dict, w.ID)), a.style(render.Style{Role: render.Muted}, w.Dict.Label()))
	}
	return nil
}

func (a *App) cmdShow(ctx context.Context, args []string) error {
	var ref *store.Ref
	switch len(args) {
	case 1:
		ref = store.ParseRef(args[0])
	case 2:
		ref = store.ParseRef(args[0] + "/" + args[1])
	}
	if ref == nil {
		return errUsage{"skarnik show <слоўнік>/<нумар>, напрыклад skarnik show belrus/27890"}
	}
	return a.showRef(ctx, *ref)
}

func (a *App) showRef(ctx context.Context, ref store.Ref) error {
	art, err := a.article(ctx, ref)
	if errors.Is(err, store.ErrNotFound) {
		fmt.Fprintf(a.Stderr, "Артыкула %s/%d няма.\n", ref.Dict, ref.ID)
		return errNothingFound
	}
	if err != nil {
		return err
	}
	if a.opts.json {
		return a.writeJSON(art)
	}
	a.printArticle(art)
	return nil
}

func parseDicts(args []string) ([]dict.Dict, error) {
	if len(args) == 0 {
		return dict.All, nil
	}
	var out []dict.Dict
	for _, s := range args {
		d, err := dict.Parse(s)
		if err != nil {
			return nil, errUsage{err.Error()}
		}
		out = append(out, d)
	}
	return out, nil
}
