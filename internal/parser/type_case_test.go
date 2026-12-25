package parser

import (
	"strings"
	"testing"

	"github.com/IlyaFeoktistov/Rech/internal/lexer"
)

const typeCaseEntities = `сущность ОшибкаДеления наследует Исключение
{
}

сущность МояПаника наследует Панику
{
}
`

func TestInheritBuiltinInAccusative(t *testing.T) {
	prog, err := parseSourceWarn(t, typeCaseEntities)
	if err != nil {
		t.Fatal(err)
	}
	if got := prog.Entities[1].BaseName; got != "Паника" {
		t.Fatalf("база МояПаника = %q, ожидалось \"Паника\"", got)
	}
	_, err = parseSource(t, "сущность МояПаника наследует Паника\n{\n}\n")
	if err == nil || !strings.Contains(err.Error(), `"Панику"`) {
		t.Fatalf("именительный после \"наследует\" - ожидалась ошибка с формой \"Панику\", получено %v", err)
	}
}

func TestRelatesToDative(t *testing.T) {
	cases := []struct {
		name, expr string
		warn       bool
	}{
		{"дательный", "о относится к ОшибкеДеления", false},
		{"встроенный в дательном", "о относится к НеверномуАргументу", false},
		{"именительный", "о относится к ОшибкаДеления", true},
		{"именительный во вставке", "`${о относится к ОшибкаДеления}`", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			src := typeCaseEntities + "функция ф(о: Исключение)\n{\n    переменная р = " + c.expr + "\n}\n"
			prog, err := parseSource(t, src)
			if err != nil {
				t.Fatal(err)
			}
			if got := len(prog.Warnings) > 0; got != c.warn {
				t.Fatalf("предупреждение = %v, ожидалось %v (%v)", got, c.warn, prog.Warnings)
			}
		})
	}
}

func TestAgreementFixesRelatesTo(t *testing.T) {
	src := typeCaseEntities + "функция ф(о: Исключение)\n{\n    переменная а = о относится к ОшибкаДеления\n    вывести `${о относится к МояПаника}`\n}\n"
	toks, err := lexer.New(src).Tokenize()
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range AgreementFixes(toks) {
		got = append(got, f.Tok.Value+"->"+f.Want)
	}
	want := "ОшибкаДеления->ОшибкеДеления МояПаника->МоейПанике"
	if strings.Join(got, " ") != want {
		t.Fatalf("исправления %v, ожидалось %s", got, want)
	}
}

func TestBareBlockMessage(t *testing.T) {
	_, err := parseSource(t, "функция главная\n{\n    {\n        Целое а = 1\n    }\n}\n")
	if err == nil || !strings.Contains(err.Error(), "без \"если\", \"пока\" или \"для\" не поддерживается") {
		t.Fatalf("ожидалось сообщение о блоке без условия, получено %v", err)
	}
}
