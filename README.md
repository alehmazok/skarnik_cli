# skarnik — Скарнік у тэрмінале

Беларускі слоўнік [Скарнік](https://skarnik.app) у камандным радку: Руска-беларускі, Беларуска-рускі і
Тлумачальны слоўнік беларускай мовы (ТСБМ). Той самы пошук, што ў праграмах для iOS і Android, з выпраўленнем
памылак і рускай раскладкай («прывитанне» → «прывітанне»). Працуе і без інтэрнэту.

```console
$ skarnik хата
ха́та  Тлумачальны
  хата, -ы, ДМ хаце, жаночы род
  1. Жылая сялянская пабудова, зрубленая з бярвення. …
  https://skarnik.app/r/tsbm/90456

хата  Беларуска-рускі
  …
```

## Усталяванне

**macOS і Linux (Homebrew):**

```sh
brew tap alehmazok/skarnik_cli https://github.com/alehmazok/skarnik_cli
brew install --cask skarnik
```

**Windows, macOS, Linux:** спампуйце архіў для сваёй сістэмы са старонкі
[Releases](https://github.com/alehmazok/skarnik_cli/releases), распакуйце і пакладзіце `skarnik` (`skarnik.exe`)
у тэчку з `PATH`.

**Go 1.26+:**

```sh
go install github.com/alehmazok/skarnik_cli/cmd/skarnik@latest
```

## Як карыстацца

```text
skarnik [опцыі] <слова>        пераклад або тлумачэнне слова
skarnik                        інтэрактыўны рэжым (выйсці: пусты радок або Ctrl+D)
skarnik search <запыт>         спіс знойдзеных слоў
skarnik show <слоўнік>/<нумар> артыкул па нумары або спасылцы skarnik.app
skarnik download [слоўнік…]    спампаваць слоўнікі для працы без інтэрнэту (~21 МБ)
skarnik update                 абнавіць спампаваныя слоўнікі
skarnik status                 што спампавана
skarnik remove [слоўнік…]      выдаліць спампаваныя слоўнікі

-d, --dict <слоўнік>  толькі адзін слоўнік: rusbel (рб), belrus (бр), tsbm (т)
-j, --json            вывад у JSON
    --offline         не звяртацца ў інтэрнэт
    --no-color        без колераў (таксама NO_COLOR=1)
```

Калі слова дакладна супадае з загалоўкам, паказваюцца артыкулы з усіх слоўнікаў, дзе яно ёсць. Калі не,
паказваецца бліжэйшае слова, а пад ім астатнія варыянты. Без аргументаў `skarnik` чытае словы па адным
на радок (`cat words.txt | skarnik --json`).

### Без інтэрнэту

Кожны артыкул, які вы адкрылі, захоўваецца на дыску разам з суседнімі (кавалкамі па 10 000 слоў). Пасля
`skarnik download` на дыску ўсе тры слоўнікі, і пошук таксама працуе лакальна. Раз на суткі `skarnik`
правярае, ці не змяніліся дадзеныя, і спампоўвае толькі змененыя кавалкі.

Тэчка дадзеных: `~/.local/share/skarnik` (Linux), `~/Library/Application Support/skarnik` (macOS),
`%LOCALAPPDATA%\skarnik` (Windows) або `SKARNIK_DATA_DIR`.

## English

`skarnik` is a command-line client for the Skarnik Belarusian dictionary (Russian–Belarusian,
Belarusian–Russian and the explanatory dictionary). It runs the same search as the Skarnik mobile apps and
reads its data from skarnik.app. Articles you open are cached on disk, and `skarnik download` saves all three
dictionaries (about 21 MB) so that it works fully offline. Run `skarnik --help` for the commands. User-facing
messages are in Belarusian.

## Распрацоўка

```sh
go test ./...
go run ./cmd/skarnik дом
```

Як усё зроблена: [CLAUDE.md](CLAUDE.md). Пытанні і прапановы: [issues](https://github.com/alehmazok/skarnik_cli/issues)
або skarnikapp@gmail.com.

Ліцэнзія MIT.
