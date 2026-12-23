package semantic

import (
	"strings"
	"testing"
)

func TestWarnRawEscape(t *testing.T) {
	cases := map[string]bool{
		`"\n"`:          true,
		`"\r\n"`:        true,
		`"текст\n"`:     true,
		`"C:\new\temp"`: false,
		`"обычный"`:     false,
	}
	for lit, want := range cases {
		prog, err := AnalyzeSource(t, "функция главная\n{\n    вывести "+lit+"\n}\n")
		if err != nil {
			t.Fatalf("%s: %v", lit, err)
		}
		got := false
		for _, w := range prog.Warnings {
			got = got || strings.Contains(w.Error(), "RECH3710") || strings.Contains(w.Error(), "экранирований нет")
		}
		if got != want {
			t.Errorf("%s: предупреждение %v, ожидалось %v", lit, got, want)
		}
	}
}
