package semantic

import (
	"testing"

	"github.com/IlyaFeoktistov/Rech/internal/ir"
)

func TestAnalyzeIndexChain(t *testing.T) {
	if _, err := AnalyzeSource(t, "функция главная\n{\n    Список<Список<Целое>> л = [[1]]\n    Целое i = 0\n    ?Целое х = л[i][i + 0]\n    вывести `${х ?? 0}`\n}\n"); err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
}

// Внутренняя часть цепочки с вызовом вычисляется один раз - через
// ir.NullBindExpr, а не повтором выражения.
func TestAnalyzeIndexChainWithCallBindsOnce(t *testing.T) {
	prog, err := AnalyzeSource(t, "функция ноль(): Целое\n{\n    вернуть 0\n}\n\nфункция главная\n{\n    Список<Список<Целое>> л = [[1]]\n    ?Целое х = л[ноль()][0]\n    вывести `${х ?? 0}`\n}\n")
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	var binds int
	var walk func(e ir.Expr)
	walk = func(e ir.Expr) {
		if _, ok := e.(*ir.NullBindExpr); ok {
			binds++
		}
		for _, c := range ir.ChildExprs(e) {
			walk(c)
		}
	}
	for _, fn := range prog.Functions {
		for _, st := range fn.Body {
			for _, c := range ir.ChildExprs(st) {
				walk(c)
			}
		}
	}
	if binds != 1 {
		t.Fatalf("NullBindExpr: %d, ожидался 1", binds)
	}
}
