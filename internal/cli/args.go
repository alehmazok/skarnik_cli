package cli

import (
	"fmt"
	"strings"

	"github.com/alehmazok/skarnik_cli/internal/dict"
)

type options struct {
	dict    dict.Dict
	json    bool
	offline bool
	noColor bool
	help    bool
	version bool
	args    []string
}

// errUsage is a mistake in the command line (exit code 2).
type errUsage struct{ msg string }

func (e errUsage) Error() string { return e.msg }

// parseArgs reads options anywhere on the line; `--` ends them.
func parseArgs(argv []string) (options, error) {
	var o options
	for i := 0; i < len(argv); i++ {
		a := argv[i]
		if a == "--" {
			o.args = append(o.args, argv[i+1:]...)
			break
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			o.args = append(o.args, a)
			continue
		}
		name, value, hasValue := strings.Cut(a, "=")
		switch name {
		case "-d", "--dict":
			if !hasValue {
				if i+1 >= len(argv) {
					return o, errUsage{"пасля " + name + " трэба назва слоўніка"}
				}
				i++
				value = argv[i]
			}
			d, err := dict.Parse(value)
			if err != nil {
				return o, errUsage{err.Error()}
			}
			o.dict = d
		case "-j", "--json":
			o.json = true
		case "--offline":
			o.offline = true
		case "--no-color", "--no-colour":
			o.noColor = true
		case "-h", "--help":
			o.help = true
		case "-v", "--version":
			o.version = true
		default:
			return o, errUsage{fmt.Sprintf("невядомая опцыя %s (гл. skarnik --help)", a)}
		}
	}
	return o, nil
}

const helpText = `Скарнік — беларускі слоўнік у тэрмінале: Руска-беларускі, Беларуска-рускі і Тлумачальны.

Выкарыстанне:
  skarnik [опцыі] <слова>        пераклад або тлумачэнне слова
  skarnik                        інтэрактыўны рэжым (выйсці: пусты радок або Ctrl+D)
  skarnik search <запыт>         спіс знойдзеных слоў
  skarnik show <слоўнік>/<нумар> артыкул па нумары або спасылцы skarnik.app
  skarnik download [слоўнік…]    спампаваць слоўнікі для працы без інтэрнэту (~21 МБ)
  skarnik update                 абнавіць спампаваныя слоўнікі
  skarnik status                 што спампавана
  skarnik remove [слоўнік…]      выдаліць спампаваныя слоўнікі

Опцыі:
  -d, --dict <слоўнік>  толькі адзін слоўнік: rusbel (рб), belrus (бр), tsbm (т)
  -j, --json            вывад у JSON
      --offline         не звяртацца ў інтэрнэт
      --no-color        без колераў (таксама NO_COLOR=1)
  -h, --help            гэтая даведка
  -v, --version         версія

Прыклады:
  skarnik дом
  skarnik -d tsbm хата
  skarnik show https://skarnik.app/r/belrus/27890

Дадзеныя бяруцца са skarnik.app. Словы, якія вы глядзелі, захоўваюцца, а пасля
skarnik download увесь пошук працуе без інтэрнэту. Тэчка дадзеных: SKARNIK_DATA_DIR.
`
