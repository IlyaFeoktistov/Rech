package cbackend

import (
	"strings"
	"testing"

	"github.com/IlyaFeoktistov/Rech/internal/ir"
)

func TestCheckSectionOrder(t *testing.T) {
	cases := []struct {
		name     string
		sections []cSection
		wantErr  string
	}{
		{
			name:     "зависимость раньше",
			sections: []cSection{{name: "a"}, {name: "b", after: []string{"a"}}},
		},
		{
			name:     "зависимость позже",
			sections: []cSection{{name: "b", after: []string{"a"}}, {name: "a"}},
			wantErr:  `"b" должна идти после "a"`,
		},
		{
			name:     "ссылка на себя",
			sections: []cSection{{name: "a", after: []string{"a"}}},
			wantErr:  `"a" должна идти после "a"`,
		},
		{
			name:     "неизвестная секция",
			sections: []cSection{{name: "a", after: []string{"нет"}}},
			wantErr:  `неизвестную секцию "нет"`,
		},
		{
			name:     "повтор имени",
			sections: []cSection{{name: "a"}, {name: "a"}},
			wantErr:  `"a" объявлена дважды`,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := checkSectionOrder(c.sections)
			if c.wantErr == "" {
				if err != nil {
					t.Fatalf("неожиданная ошибка: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Fatalf("ошибка %v, ожидалось %q", err, c.wantErr)
			}
		})
	}
}

func TestWriteSectionsConditionsAndNewlines(t *testing.T) {
	flag := false
	sections := []cSection{
		{name: "always", code: lit("A")},
		{name: "bare", bare: true, code: lit("B")},
		// Условие читается в момент вывода: "setter" выставляет флаг для "late".
		{name: "setter", bare: true, code: text(func() string { flag = true; return "" })},
		{name: "late", when: func() bool { return flag }, code: lit("L")},
		{name: "off", when: func() bool { return false }, code: lit("X")},
	}
	var sb strings.Builder
	if err := writeSections(&sb, sections); err != nil {
		t.Fatal(err)
	}
	if got, want := sb.String(), "A\nBL\n"; got != want {
		t.Fatalf("вывод %q, ожидалось %q", got, want)
	}
}

// Порядок таблицы не зависит от программы: условия секций не входят в
// проверку.
func TestFileSectionsOrder(t *testing.T) {
	if err := checkSectionOrder(fileSections(&irGenCtx{}, &ir.Program{}, &cParts{})); err != nil {
		t.Fatal(err)
	}
}
