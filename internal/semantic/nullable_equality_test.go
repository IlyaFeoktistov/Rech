package semantic

import (
	"strings"
	"testing"

	"github.com/IlyaFeoktistov/Rech/internal/ir"
)

func TestAnalyzeNullableEqualityOK(t *testing.T) {
	_, err := AnalyzeSource(t, `
сущность Узел {
    имеет:
        Целое номер
        ?Узел следующий
}
функция главная {
    ?Целое а = 5
    ?Целое б = Ничто
    ?Строка с = "да"
    переменная у = новый Узел(номер: 1)
    утверждать а == 5
    утверждать 5 == а
    утверждать б != 5
    утверждать а != б
    утверждать с == "да"
    утверждать у.следующий?.номер != 5
}
`)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
}

// TestAnalyzeNullableEqualityEvaluatesOperandsOnce - каждый операнд
// связан ir.NullBindExpr и вычисляется один раз.
func TestAnalyzeNullableEqualityEvaluatesOperandsOnce(t *testing.T) {
	prog := parseProgram(t, `
функция счёт(): ?Целое {
    вернуть 1
}
функция главная {
    вывести счёт() == 1
}
`)
	fn := findFunc(prog, "главная")
	outer, ok := fn.Body[0].(*ir.PrintStmt).Value.(*ir.NullBindExpr)
	if !ok {
		t.Fatalf("ожидался ir.NullBindExpr, получено %T", fn.Body[0].(*ir.PrintStmt).Value)
	}
	if _, ok := outer.Value.(*ir.CallExpr); !ok {
		t.Fatalf("левый операнд должен вычисляться в NullBindExpr, получено %T", outer.Value)
	}
	if _, ok := outer.Body.(*ir.NullBindExpr); !ok {
		t.Fatalf("правый операнд должен вычисляться во вложенном NullBindExpr, получено %T", outer.Body)
	}
}

func TestAnalyzeNullableOrderingRejected(t *testing.T) {
	for _, op := range []string{"<", ">", "<=", ">="} {
		_, err := AnalyzeSource(t, `
функция главная {
    ?Целое а = 5
    вывести а `+op+` 6
}
`)
		if err == nil || !strings.Contains(err.Error(), "RECH3140") {
			t.Fatalf("%s: ожидалась ошибка RECH3140, получено: %v", op, err)
		}
	}
}

func TestAnalyzeNullableEqualityMismatchedTypesRejected(t *testing.T) {
	_, err := AnalyzeSource(t, `
функция главная {
    ?Целое а = 5
    вывести а == "5"
}
`)
	if err == nil || !strings.Contains(err.Error(), `оператор "==" не поддерживается для типов ?Целое и Строка`) {
		t.Fatalf("ожидалась ошибка о несравнимых типах, получено: %v", err)
	}
}
