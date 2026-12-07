package dict

import "testing"

func TestParse(t *testing.T) {
	for in, want := range map[string]Dict{"belrus": BelRus, "BE-RU": BelRus, "бр": BelRus, "rb": RusBel, "ru-be": RusBel, " т ": TSBM, "ТСБМ": TSBM} {
		if got, err := Parse(in); err != nil || got != want {
			t.Errorf("%q: %v %v", in, got, err)
		}
	}
	if _, err := Parse("en"); err == nil {
		t.Error("en")
	}
}
