package parser

import "github.com/IlyaFeoktistov/Rech/internal/lexer"

// AgreementFix - модификатор Tok, вместо которого нужна форма Want.
type AgreementFix struct {
	Tok  lexer.Token
	Want string
}

// AgreementFixes - рассогласованные формы в потоке токенов toks, включая
// вставки "${...}" шаблонных строк (общая часть быстрого исправления LSP и
// rech fmt): модификаторы и "новый" по роду/числу, тип после "относится к"
// по падежу.
func AgreementFixes(toks []lexer.Token) []AgreementFix {
	segs := tokenSegments(toks)
	dt := newDativeTypes(toks)
	var out []AgreementFix
	for _, seg := range segs {
		out = append(out, modifierFixes(seg)...)
		out = append(out, dt.fixes(seg)...)
	}
	return out
}

// tokenSegments - toks и токены каждой вставки "${...}" шаблонных строк
// (рекурсивно) отдельными последовательностями: соседство токенов через
// границу вставки ничего не значит.
func tokenSegments(toks []lexer.Token) [][]lexer.Token {
	segs := [][]lexer.Token{toks}
	for _, t := range toks {
		for _, part := range t.Parts {
			if !part.Expr {
				continue
			}
			if sub, err := lexer.TemplatePartTokens(part); err == nil {
				segs = append(segs, tokenSegments(sub)...)
			}
		}
	}
	return segs
}

// modifierFixes - модификаторы и "новый", не согласованные по роду/числу.
func modifierFixes(toks []lexer.Token) []AgreementFix {
	var out []AgreementFix
	check := func(mod lexer.Token, typeName string) {
		if want, ok := ModifierFormFor(mod, typeName); ok && want != mod.Value {
			out = append(out, AgreementFix{Tok: mod, Want: want})
		}
	}
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		if t.Type == lexer.KwNew {
			if i+1 < len(toks) && toks[i+1].Type == lexer.IDENT {
				check(t, toks[i+1].Value)
			}
			continue
		}
		if !isAgreeingModifier(t.Type) {
			continue
		}
		j := i
		for j < len(toks) && isAgreeingModifier(toks[j].Type) {
			j++
		}
		if typeName, ok := typeBeforeName(toks, j); ok {
			for _, mod := range toks[i:j] {
				check(mod, typeName)
			}
		}
		i = j - 1
	}
	return out
}

func isAgreeingModifier(t lexer.TokenType) bool {
	switch t {
	case lexer.KwStatic, lexer.KwPrivate, lexer.KwPublic, lexer.KwProtected, lexer.KwInternal:
		return true
	}
	return false
}

// typeBeforeName - с позиции i записано "Тип имя" (объявление с типом
// первым): возвращает внешнее имя типа. Метод ("имя(") и объявления с
// ключевым словом ("функция", "сущность", ...) - не оно.
func typeBeforeName(toks []lexer.Token, i int) (string, bool) {
	for i < len(toks) && (toks[i].Type == lexer.QUESTION || toks[i].Type == lexer.STAR) {
		i++
	}
	if i >= len(toks) || toks[i].Type != lexer.IDENT {
		return "", false
	}
	typeName := toks[i].Value
	i++
	if i < len(toks) && toks[i].Type == lexer.LT {
		depth := 0
		for ; i < len(toks); i++ {
			switch toks[i].Type {
			case lexer.LT:
				depth++
			case lexer.GT:
				depth--
			case lexer.SHR:
				depth -= 2
			}
			if depth <= 0 {
				i++
				break
			}
		}
	}
	if i < len(toks) && toks[i].Type == lexer.LPAREN {
		// "Вызываемый(...): Тип имя" - сигнатура до ")" и тип результата.
		depth := 0
		for ; i < len(toks); i++ {
			if toks[i].Type == lexer.LPAREN {
				depth++
			} else if toks[i].Type == lexer.RPAREN {
				depth--
				if depth == 0 {
					i++
					break
				}
			}
		}
		if i+1 < len(toks) && toks[i].Type == lexer.COLON && toks[i+1].Type == lexer.IDENT {
			i += 2
		}
	}
	if i < len(toks) && toks[i].Type == lexer.IDENT {
		return typeName, true
	}
	return "", false
}
