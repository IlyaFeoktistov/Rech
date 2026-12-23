package semantic

import (
	"strings"
	"testing"
)

func TestNewFieldInitsErrors(t *testing.T) {
	const ent = `
сущность А
{
    имеет:
        Целое             н
        приватная Строка  секрет
}

функция главная
{
    переменная а = %s
}
`
	cases := map[string]struct{ expr, want string }{
		"нет поля":       {`новая А(м: 1)`, "нет поля"},
		"повтор":         {`новая А(н: 1, н: 2)`, "более одного раза"},
		"тип":            {`новая А(н: "1")`, "должно быть типа"},
		"приватное поле": {`новая А(секрет: "x")`, "секрет"},
		"позиционно":     {`новая А(1)`, "по имени"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := AnalyzeSource(t, strings.Replace(ent, "%s", c.expr, 1))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("ожидалась ошибка с %q, получено %v", c.want, err)
			}
		})
	}
}
