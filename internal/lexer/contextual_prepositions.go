package lexer

// contextualPrepositionKinds - предлоги, которые в грамматике всегда стоят
// прямо перед словом ("с кем", "сложить с числом", "относится к Типу",
// "для x в списке"): там, где за ними не слово, это обычное имя ("Целое с =
// 0", "с + 1", "ф(к)"). "для"/"от"/"до"/"из" так не освобождаются - после
// них в конструкциях бывает число или литерал ("от 0 до 10").
var contextualPrepositionKinds = map[TokenType]bool{
	KwWith:   true,
	KwToward: true,
	KwIn:     true,
}

// contextualPrepositions - предлог из contextualPrepositionKinds, за которым
// не идёт слово, становится IDENT. Справа налево: в "для х в в {" второе "в"
// - имя, и тогда первое стоит перед словом. Исключение - "в" между именем и
// "["/"(" ("для x в [1, 2]", "для x в (а ?? б)"): два имени подряд в
// выражении не стоят, значит это предлог.
func contextualPrepositions(toks []Token) []Token {
	for i := len(toks) - 1; i >= 0; i-- {
		if !contextualPrepositionKinds[toks[i].Type] {
			continue
		}
		if i+1 < len(toks) && toks[i+1].Type == IDENT {
			continue
		}
		// Слева ещё не обработанный предлог ("для к, с в [") - тоже имя.
		if toks[i].Type == KwIn && i > 0 && (toks[i-1].Type == IDENT || contextualPrepositionKinds[toks[i-1].Type]) && i+1 < len(toks) &&
			(toks[i+1].Type == LBRACKET || toks[i+1].Type == LPAREN) {
			continue
		}
		toks[i].Type = IDENT
	}
	return toks
}
