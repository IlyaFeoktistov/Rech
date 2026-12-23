package parser

import (
	"errors"
	"strings"
	"testing"

	"github.com/IlyaFeoktistov/Rech/internal/diagnostics"
)

// TestParseHintErrors - служебное слово на месте имени названо служебным
// словом. "с"/"к"/"в" перед не-словом - обычные имена (lexer,
// contextualPrepositions), "для"/"от"/"до"/"из" - всегда служебные.
func TestParseHintErrors(t *testing.T) {
	cases := []struct{ src, wantMsg, wantHint string }{
		{"функция ф(до: Целое): Целое\n{\n    вернуть 1\n}\n", `служебное слово "до"`, `выберите другое имя, например "до_"`},
		{"функция главная\n{\n    Список<Целое> для = []\n}\n", `служебное слово "для"`, `выберите другое имя, например "для_"`},
	}
	for _, c := range cases {
		_, err := parseSource(t, c.src)
		var d *diagnostics.Diagnostic
		if !errors.As(err, &d) || !strings.Contains(d.Message, c.wantMsg) || d.Hint != c.wantHint {
			t.Errorf("%q: получено %v", c.src, err)
		}
	}
}

func TestParseContextualPrepositionsAsNames(t *testing.T) {
	for _, src := range []string{
		"функция ф(в: Целое): Целое\n{\n    вернуть в\n}\n",
		"функция главная\n{\n    Список<Целое> с = []\n    Целое к = 1\n}\n",
	} {
		if _, err := parseSource(t, src); err != nil {
			t.Errorf("%q: %v", src, err)
		}
	}
}
