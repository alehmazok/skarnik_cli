package cli

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/alehmazok/skarnik_cli/internal/dict"
	"github.com/alehmazok/skarnik_cli/internal/render"
	"github.com/alehmazok/skarnik_cli/internal/store"
)

// megabytes formats a size the Belarusian way: «3,9 МБ».
func megabytes(b int64) string {
	return strings.Replace(fmt.Sprintf("%.1f МБ", float64(b)/1e6), ".", ",", 1)
}

func (a *App) progress() store.Progress {
	last := time.Time{}
	return func(d dict.Dict, done, total int, bytes int64) {
		if !a.StderrTTY {
			return
		}
		if done < total && time.Since(last) < 100*time.Millisecond {
			return
		}
		last = time.Now()
		fmt.Fprintf(a.Stderr, "\r\x1b[K%s: %d/%d (%s)", d.Label(), done, total, megabytes(bytes))
		if done == total {
			fmt.Fprintln(a.Stderr)
		}
	}
}

func (a *App) waitNotice() {
	a.store.Client.Wait = func(d time.Duration) {
		fmt.Fprintf(a.Stderr, "skarnik.app рыхтуе слоўнікі, чакаю %d с…\n", int(d.Seconds()))
	}
}

func (a *App) cmdDownload(ctx context.Context, args []string) error {
	dicts, err := parseDicts(args)
	if err != nil {
		return err
	}
	a.waitNotice()
	if err := a.store.Download(ctx, dicts, a.progress()); err != nil {
		return fmt.Errorf("не ўдалося спампаваць: %w", err)
	}
	names := make([]string, len(dicts))
	for i, d := range dicts {
		names[i] = d.Label()
	}
	fmt.Fprintf(a.Stdout, "Гатова: %s. Тэчка: %s\n", strings.Join(names, ", "), a.store.Dir)
	return nil
}

func (a *App) cmdUpdate(ctx context.Context) error {
	a.waitNotice()
	n, err := a.store.Update(ctx, a.progress())
	if err != nil {
		return fmt.Errorf("не ўдалося абнавіць: %w", err)
	}
	if n == 0 {
		fmt.Fprintln(a.Stdout, "Усё ўжо абноўлена.")
	} else {
		fmt.Fprintf(a.Stdout, "Абноўлена частак: %d.\n", n)
	}
	return nil
}

func (a *App) cmdStatus(ctx context.Context) error {
	sts, err := a.store.Status(ctx)
	if a.opts.json {
		return a.writeJSON(map[string]any{"dir": a.store.Dir, "dicts": sts})
	}
	if err != nil {
		fmt.Fprintf(a.Stderr, "skarnik.app недаступны, паказваю толькі тое, што на дыску (%v)\n", err)
	}
	for _, st := range sts {
		var state string
		switch {
		case st.Complete() && st.Outdated > 0:
			state = fmt.Sprintf("спампаваны, абнаўленняў: %d (skarnik update)", st.Outdated)
		case st.Complete():
			state = "спампаваны"
		case st.LocalShards > 0 && st.Shards > 0:
			state = fmt.Sprintf("часткова: %d з %d", st.LocalShards, st.Shards)
		case st.LocalShards > 0:
			state = fmt.Sprintf("на дыску частак: %d", st.LocalShards)
		default:
			state = "не спампаваны"
		}
		size := megabytes(st.LocalBytes)
		if st.Bytes > 0 {
			size += " з " + megabytes(st.Bytes)
		}
		fmt.Fprintf(a.Stdout, "%-16s %s  %s\n", st.Dict.Label(), state, a.style(render.Style{Role: render.Muted}, size))
	}
	fmt.Fprintf(a.Stdout, "%s %s\n", a.style(render.Style{Role: render.Muted}, "Тэчка:"), a.store.Dir)
	return nil
}

func (a *App) cmdRemove(_ context.Context, args []string) error {
	dicts, err := parseDicts(args)
	if err != nil {
		return err
	}
	if err := a.store.Remove(dicts); err != nil {
		return err
	}
	fmt.Fprintln(a.Stdout, "Выдалена.")
	return nil
}
