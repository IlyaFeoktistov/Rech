package parser

import (
	"unicode"
	"unicode/utf8"

	"github.com/IlyaFeoktistov/Rech/internal/lexer"
	"github.com/IlyaFeoktistov/Rech/internal/morph"
	"github.com/IlyaFeoktistov/Rech/internal/rtmsg"
)

// builtinTypeNouns - встроенные типы, на которые программа ссылается
// склонённой формой: "наследует Панику", "относится к ОшибкеФайла".
func builtinTypeNouns() []string {
	names := []string{"Исключение"}
	names = append(names, rtmsg.PanicKinds...)
	return append(names, rtmsg.ErrorKinds...)
}

func registerBuiltinTypeNouns(d *morph.Dictionary) {
	for _, name := range builtinTypeNouns() {
		_ = d.RegisterNoun(name, morph.AnimacyOf(name))
	}
}

// resolveDativeTypeRef - имя типа после "относится к": "к" управляет
// дательным падежом ("относится к ОшибкеДеления"). Дательная форма
// известного типа даёт его имя; именительная, у которой дательный другой, -
// предупреждение RECH2004 (rech fmt исправляет); неизвестная форма
// принимается как написано.
func (p *Parser) resolveDativeTypeRef(tok lexer.Token) string {
	for _, a := range p.dict.Analyze(tok.Value) {
		if a.POS == morph.Noun && a.Tag.Case == morph.Dative {
			return a.Lemma
		}
	}
	if want, ok := dativeForm(p.dict, tok.Value); ok {
		p.softAgree(errAt(tok.Line, tok.Col, CodeModifierAgree, "после \"относится к\" имя типа - в дательном падеже").
			WithHint("требует форму %q, получено %q", want, tok.Value))
	}
	return tok.Value
}

// dativeForm - дательная форма типа name, если name - его именительная
// форма и дательная от неё отличается.
func dativeForm(d *morph.Dictionary, name string) (string, bool) {
	for _, a := range d.Analyze(name) {
		if a.POS != morph.Noun || a.Tag.Case != morph.Nominative {
			continue
		}
		if dat, ok := d.FormOf(a.Lemma, morph.Dative); ok && dat != name {
			return dat, true
		}
	}
	return "", false
}

// dativeTypes - типы, известные исправлению "относится к <Тип>":
// встроенные, объявленные в файле и производные типы состояний. Словарь -
// от нестрогого разбора файла, в нём уже зарегистрированы все эти имена.
type dativeTypes struct {
	dict  *morph.Dictionary
	known map[string]bool
}

func newDativeTypes(toks []lexer.Token) dativeTypes {
	p := New(toks)
	prog, _ := p.ParseProgramLenient()
	dt := dativeTypes{dict: p.dict, known: map[string]bool{}}
	for _, name := range builtinTypeNouns() {
		dt.known[name] = true
	}
	if prog == nil {
		return dt
	}
	for _, e := range prog.Entities {
		dt.known[e.Name] = true
		for _, st := range e.States {
			dt.known[st.TypeName] = true
		}
	}
	for _, it := range prog.Interfaces {
		dt.known[it.Name] = true
	}
	for _, u := range prog.Uses {
		for _, n := range u.Names {
			if isTypeName(n.Alias) {
				dt.known[n.Alias] = true
			}
		}
	}
	return dt
}

// fixes - "относится к <Тип>" в именительном падеже там, где дательный
// другой.
func (dt dativeTypes) fixes(toks []lexer.Token) []AgreementFix {
	var out []AgreementFix
	for i := 0; i+2 < len(toks); i++ {
		if toks[i].Type != lexer.KwRelates || toks[i+1].Type != lexer.KwToward || toks[i+2].Type != lexer.IDENT {
			continue
		}
		name := toks[i+2]
		if !dt.known[name.Value] {
			continue
		}
		if want, ok := dativeForm(dt.dict, name.Value); ok {
			out = append(out, AgreementFix{Tok: name, Want: want})
		}
	}
	return out
}

// isTypeName - имя с заглавной буквы: тип (функции и переменные - со
// строчной).
func isTypeName(name string) bool {
	r, _ := utf8.DecodeRuneInString(name)
	return unicode.IsUpper(r)
}
