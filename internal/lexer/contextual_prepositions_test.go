package lexer

import "testing"

func TestContextualPrepositions(t *testing.T) {
	cases := []struct {
		src  string
		want []TokenType
	}{
		{"с = 1", []TokenType{IDENT, ASSIGN, INT}},
		{"сложить с числом", []TokenType{IDENT, KwWith, IDENT}},
		{"для х в в {", []TokenType{KwFor, IDENT, KwIn, IDENT, LBRACE}},
		{"относится к Типу", []TokenType{KwRelates, KwToward, IDENT}},
		{"ф(к)", []TokenType{IDENT, LPAREN, IDENT, RPAREN}},
		{"от 0 до 10", []TokenType{KwFrom, INT, KwTo, INT}},
		{"для х в [1]", []TokenType{KwFor, IDENT, KwIn, LBRACKET, INT, RBRACKET}},
		{"для к, с в (а)", []TokenType{KwFor, IDENT, COMMA, IDENT, KwIn, LPAREN, IDENT, RPAREN}},
		{"вернуть в[0]", []TokenType{KwReturn, IDENT, LBRACKET, INT, RBRACKET}},
	}
	for _, c := range cases {
		toks, err := New(c.src).Tokenize()
		if err != nil {
			t.Fatalf("%s: %v", c.src, err)
		}
		for i, want := range c.want {
			if toks[i].Type != want {
				t.Errorf("%q: токен %d %q - %v, ожидалось %v", c.src, i, toks[i].Value, toks[i].Type, want)
			}
		}
	}
}
