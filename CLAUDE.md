# CLAUDE.md — skarnik CLI

Command-line client for the Skarnik Belarusian dictionary (Рус-Бел, Бел-Рус, ТСБМ). Sibling of skarnik_ios,
skarnik_android and skarnik.app. MIT, public.

## Roles

Aleh owns product (what to build, user-visible texts, release timing). Claude owns every technical decision and
states it instead of asking. One thread = one feature = one PR, with tests.

## Commands

```bash
go test ./...                                  # unit + CLI tests (fake skarnik.app, no network)
SKARNIK_TEST_INDEX=<dir> go test -run TestGolden ./internal/search   # vs the apps' results (CI downloads the index)
go run ./cmd/skarnik дом                       # try it against the live skarnik.app
go run github.com/goreleaser/goreleaser/v2@latest release --snapshot --clean --skip=publish   # local release build
```

Release: push a `vX.Y.Z` tag. `.github/workflows/release.yml` runs GoReleaser: binaries for
linux/darwin/windows × amd64/arm64 on GitHub Releases, and `Casks/skarnik.rb` committed to `main` (this repo is
its own Homebrew tap). `go install …/cmd/skarnik@latest` also works (version from build info).

## Layout

- `cmd/skarnik` — main: terminal detection, signals, Windows VT mode, version.
- `internal/cli` — argument parsing (options anywhere, `--` ends them), commands, output, JSON.
- `internal/search` — port of skarnik.app `lib/search/engine.ts` (= skarnik_android `SearchWordsUseCase`).
  Keep it in step with those: same stages, limits, letter substitutions, tie order (rusbel, belrus, tsbm, id).
  `testdata/app-search.json` is copied from skarnik.app `lib/search/__fixtures__`.
- `internal/store` — HTTP client and on-disk data. `internal/render` — translation HTML → terminal text.
- `internal/fakesite` — in-memory skarnik.app + admin API for tests.

## Data rules (do not break)

- **No Supabase.** The Supabase Free quota is over its egress limit; the apps moved offline downloads to
  skarnik.app for that reason. The CLI reads only skarnik.app:
  `/offline-data/manifest.json` + `/offline-data/<dict>/<n>.ndjson` (web shards: id, text, stress, sanitized html,
  redirectTo; gzip; 10,000 ids per shard) and `/api/search` (in-memory on the server).
- Article lookup order: shard on disk → that shard from skarnik.app (kept on disk) → skarnik_admin
  `GET https://skarnik.play.of.by/api/words/<dict>/<id>/` only when skarnik.app can't be reached. This replaces
  the apps' "offline db → Supabase → admin API" order, minus Supabase. A `redirect_to` is followed (≤3 hops).
- Never add a code path that downloads whole dictionaries without the user running `download`, or that reads
  the manifest more than once a day per machine (`ManifestMaxAge`). Wait out `503 Retry-After` (≤30 s, 3 tries).
- Search runs locally only when all three dictionaries are on disk (equal headwords are ordered across
  dictionaries); otherwise `/api/search`, and the partial local index only as an offline fallback.
- skarnik.by is not ours: never call or mention it.

## Conventions

- User-visible messages in Belarusian; README in Belarusian with a short English section. Never put the
  developer's personal info anywhere public; contact is skarnikapp@gmail.com.
- Colours: legacy HTML colours map to roles like skarnik_android `HtmlColorRole` (accent, label, muted, hidden),
  printed with the terminal's own ANSI palette. No colour when stdout isn't a TTY, with `--no-color`, `NO_COLOR`,
  `TERM=dumb` or `--json`; `CLICOLOR_FORCE` forces it.
- Exit codes: 0 found, 1 not found or error, 2 usage, 130 interrupted.
- Dependencies: stdlib + golang.org/x/net/html (+ x/sys on Windows). Think twice before adding more.
- Versions: Go, actions and GoReleaser at their latest stable, checked on the release pages, never from memory.
  Dependabot groups weekly updates.
