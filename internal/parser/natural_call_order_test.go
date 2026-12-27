package parser

import (
	"strings"
	"testing"

	"github.com/IlyaFeoktistov/Rech/internal/ast"
)

const naturalOrderFuncs = `
функция оформить(что: Строка, кому: Строка): Строка { вернуть что + кому }
функция отправить(что: Строка): Строка { вернуть что }
`

// wantOrderCall проверяет, что e - вызов "оформить" с аргументами
// (заказ, клиент) в порядке параметров.
func wantOrderCall(t *testing.T, e ast.Expr) {
	t.Helper()
	call, ok := e.(*ast.CallExpr)
	if !ok || call.Callee != "оформить" || len(call.Args) != 2 {
		t.Fatalf("ожидался вызов \"оформить\" с двумя аргументами, получено %#v", e)
	}
	for i, want := range []string{"заказ", "клиент"} {
		if id, ok := call.Args[i].(*ast.Identifier); !ok || id.Name != want {
			t.Fatalf("аргумент %d: ожидалось %q, получено %#v", i, want, call.Args[i])
		}
	}
}

func TestNaturalCallArgsBeforeVerbStatement(t *testing.T) {
	for _, phrase := range []string{
		"оформить заказ клиенту",
		"оформить клиенту заказ",
		"клиенту оформить заказ",
		"заказ оформить клиенту",
		"заказ клиенту оформить",
		"клиенту заказ оформить",
	} {
		t.Run(phrase, func(t *testing.T) {
			prog, err := parseSource(t, naturalOrderFuncs+`
функция главная {
    переменная заказ = "книга"
    переменная клиент = "Оля"
    `+phrase+`
}
`)
			if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
			stmt := prog.Functions[2].Body[2].(*ast.ExprStmt)
			wantOrderCall(t, stmt.Call)
		})
	}
}

func TestNaturalCallArgsBeforeVerbExpression(t *testing.T) {
	prog, err := parseSource(t, naturalOrderFuncs+`
функция главная {
    переменная заказ = "книга"
    переменная клиент = "Оля"
    переменная р = клиенту оформить заказ
    вывести заказ клиенту оформить
    клиенту оформить заказ и вывести
}
`)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	body := prog.Functions[2].Body
	wantOrderCall(t, body[2].(*ast.VarDecl).Value)
	wantOrderCall(t, body[3].(*ast.PrintStmt).Value)
	wantOrderCall(t, body[4].(*ast.PrintStmt).Value)
}

func TestNaturalCallArgsBeforeVerbKeepsOrdinaryStatements(t *testing.T) {
	_, err := parseSource(t, naturalOrderFuncs+`
сущность Счёт {
    имеет:
        Целое сумма
    пополнить(н: Целое) { этот.сумма = этот.сумма + н }
}
функция главная {
    переменная x = 1
    x = x + 1
    x++
    переменная список = [1, 2]
    список[0] = 3
    Счёт счёт = новый Счёт()
    счёт.пополнить(x)
    Целое y = x
    отправить("а")
}
`)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
}

func TestNaturalCallArgsBeforeVerbErrors(t *testing.T) {
	cases := []struct {
		name, stmt, want string
	}{
		{"два глагола", "клиенту оформить заказ отправить", "два слова - имена функций"},
		{"два глагола подряд", "заказ отправить оформить клиенту", "два слова - имена функций"},
		{"функция и переменная", "переменная оформить = \"x\"\n    клиенту оформить заказ", "и функция, и переменная"},
		{"лишнее слово", "заказ клиенту клиенту оформить", "лишняя"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := parseSource(t, naturalOrderFuncs+`
функция главная {
    переменная заказ = "книга"
    переменная клиент = "Оля"
    `+c.stmt+`
}
`)
			if err == nil {
				t.Fatal("ожидалась ошибка")
			}
			if !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), "RECH2007") {
				t.Fatalf("ожидалась ошибка RECH2007 с %q, получено: %v", c.want, err)
			}
		})
	}
}

func TestNaturalCallArgsBeforeVerbStartsWithPreposition(t *testing.T) {
	prog, err := parseSource(t, `
функция сложить(что: Целое, кем: Целое): Целое { вернуть что + кем }
функция главная {
    переменная число = 2
    переменная показатель = 3
    с показателем сложить число
    переменная р = с показателем сложить число
}
`)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	body := prog.Functions[1].Body
	for _, e := range []ast.Expr{body[2].(*ast.ExprStmt).Call, body[3].(*ast.VarDecl).Value} {
		call, ok := e.(*ast.CallExpr)
		if !ok || call.Callee != "сложить" || len(call.Args) != 2 {
			t.Fatalf("ожидался вызов \"сложить\", получено %#v", e)
		}
		if a, b := call.Args[0].(*ast.Identifier), call.Args[1].(*ast.Identifier); a.Name != "число" || b.Name != "показатель" {
			t.Fatalf("неверные аргументы: %q, %q", a.Name, b.Name)
		}
	}
}
