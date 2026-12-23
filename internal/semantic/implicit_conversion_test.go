package semantic

import (
	"strings"
	"testing"
)

func TestAnalyzeRejectsImplicitNarrowing(t *testing.T) {
	cases := map[string]string{
		"сужение целого":           "Целое ш = 1\n    Целое32 х = ш",
		"Натуральное в Целое":      "Натуральное н = 5\n    Целое ш = н",
		"Действительное в Дробное": "Действительное д = 1.5\n    Дробное х = д",
		"двоичное в Десятичное":    "Действительное д = 1.5\n    Десятичное х = д",
		"дробное в целое":          "Дробное д = 1.5\n    Целое х = д",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := AnalyzeSource(t, "функция главная\n{\n    "+body+"\n}\n")
			if err == nil {
				t.Fatal("ожидалась ошибка типа")
			}
		})
	}
}

func TestAnalyzeRejectsImplicitBoxingOfInterface(t *testing.T) {
	_, err := AnalyzeSource(t, `
интерфейс Фигура
{
    площадь(): Целое
}

функция описать(ф: Фигура): Значение
{
    вернуть ф
}

функция главная
{
}
`)
	if err == nil || !strings.Contains(err.Error(), "интерфейсно-типизированное") {
		t.Fatalf("ожидалась ошибка про интерфейс, получено %v", err)
	}
}
