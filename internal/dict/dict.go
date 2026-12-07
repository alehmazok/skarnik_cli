// Package dict names the three Skarnik dictionaries.
package dict

import (
	"fmt"
	"strings"
)

// Dict is a dictionary direction as skarnik.app and the apps spell it.
type Dict string

const (
	BelRus Dict = "belrus"
	RusBel Dict = "rusbel"
	TSBM   Dict = "tsbm"
)

// All lists the dictionaries in the order the CLI shows and downloads them.
var All = []Dict{BelRus, RusBel, TSBM}

// Label is the dictionary's Belarusian name.
func (d Dict) Label() string {
	switch d {
	case BelRus:
		return "Беларуска-рускі"
	case RusBel:
		return "Руска-беларускі"
	case TSBM:
		return "Тлумачальны"
	}
	return string(d)
}

var aliases = map[string]Dict{
	"belrus": BelRus, "bel-rus": BelRus, "be-ru": BelRus, "br": BelRus, "бр": BelRus, "бел-рус": BelRus,
	"rusbel": RusBel, "rus-bel": RusBel, "ru-be": RusBel, "rb": RusBel, "рб": RusBel, "рус-бел": RusBel,
	"tsbm": TSBM, "t": TSBM, "тсбм": TSBM, "т": TSBM,
}

// Parse accepts the canonical names and a few short or Cyrillic aliases, case-insensitively.
func Parse(s string) (Dict, error) {
	if d, ok := aliases[strings.ToLower(strings.TrimSpace(s))]; ok {
		return d, nil
	}
	return "", fmt.Errorf("невядомы слоўнік %q (belrus, rusbel або tsbm)", s)
}
