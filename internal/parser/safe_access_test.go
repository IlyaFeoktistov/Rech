package parser

import (
	"strings"
	"testing"

	"github.com/IlyaFeoktistov/Rech/internal/ast"
)

// TestParseSafeAccessChain - "?." связывается как ".": сильнее "??" и
// бинарных операторов, цепочка "а?.б?.в(1)" уходит влево.
func TestParseSafeAccessChain(t *testing.T) {
	prog, err := parseSource(t, `
функция главная {
    вывести а?.б?.в(1) ?? 0 + 1
}
`)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	pr := prog.Functions[0].Body[0].(*ast.PrintStmt)
	co, ok := pr.Value.(*ast.BinaryExpr)
	if !ok || co.Op != "??" {
		t.Fatalf("ожидался \"??\" на верхнем уровне, получено %#v", pr.Value)
	}
	call, ok := co.Left.(*ast.MethodCallExpr)
	if !ok || !call.Safe || call.Method != "в" || len(call.Args) != 1 {
		t.Fatalf("ожидался безопасный вызов \"в(1)\", получено %#v", co.Left)
	}
	field, ok := call.Receiver.(*ast.FieldAccess)
	if !ok || !field.Safe || field.Field != "б" {
		t.Fatalf("ожидалось безопасное поле \"б\", получено %#v", call.Receiver)
	}
	if _, ok := co.Right.(*ast.BinaryExpr); !ok {
		t.Fatalf("справа от \"??\" ожидалось \"0 + 1\", получено %#v", co.Right)
	}
}

// TestParseSafeAccessStatements - "?.метод()" инструкцией после имени,
// вызова, индекса и цепочки на следующей строке.
func TestParseSafeAccessStatements(t *testing.T) {
	prog, err := parseSource(t, `
функция главная {
    а?.м()
    ф()?.м()
    сп[0]?.м()
    а.б?.м()
    а
        ?.м()
}
`)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	body := prog.Functions[0].Body
	if len(body) != 5 {
		t.Fatalf("ожидалось 5 инструкций, получено %d", len(body))
	}
	for i, s := range body {
		es, ok := s.(*ast.ExprStmt)
		if !ok || es.MethodCall == nil || !es.MethodCall.Safe {
			t.Fatalf("инструкция %d: ожидался безопасный вызов метода, получено %#v", i, s)
		}
	}
}

// TestParseSafeAccessWriteRejected - запись через "?." - ошибка разбора.
func TestParseSafeAccessWriteRejected(t *testing.T) {
	for _, stmt := range []string{"а?.б = 1", "а?.б += 1", "а?.б++", "сп[0]?.б = 1", "ф()?.б = 1", "а.б?.в = 1"} {
		_, err := parseSource(t, "функция главная {\n    "+stmt+"\n}\n")
		if err == nil || !strings.Contains(err.Error(), "RECH2011") || !strings.Contains(err.Error(), "через \"?.\" не поддерживается") {
			t.Fatalf("%s: ожидалась ошибка про запись через \"?.\", получено %v", stmt, err)
		}
	}
}
