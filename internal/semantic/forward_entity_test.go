package semantic

import (
	"strings"
	"testing"
)

func TestEntityFieldForwardReferences(t *testing.T) {
	ok := "сущность Узел\n{\n    имеет:\n        ?Лист лист\n}\n\nсущность Лист\n{\n    имеет:\n        ?Узел предок\n}\n\nфункция главная\n{\n}\n"
	if _, err := AnalyzeSource(t, ok); err != nil {
		t.Fatalf("взаимные ссылки сущностей: %v", err)
	}
	cases := map[string]struct{ src, want string }{
		"структура ниже по значению": {"структура А\n{\n    имеет:\n        Б б\n}\n\nструктура Б\n{\n    имеет:\n        Целое x\n}\n\nфункция главная\n{\n}\n", `структура "Б" хранится по значению и должна быть объявлена выше`},
		"структура в себе":           {"структура А\n{\n    имеет:\n        ?А а\n}\n\nфункция главная\n{\n}\n", "размер бесконечен"},
		"база ниже":                  {"сущность Б наследует А\n{\n}\n\nсущность А\n{\n}\n\nфункция главная\n{\n}\n", "базовая сущность должна быть объявлена выше"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := AnalyzeSource(t, c.src)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("ожидалась ошибка %q, получено %v", c.want, err)
			}
		})
	}
}
