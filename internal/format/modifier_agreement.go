package format

import (
	"strings"

	"github.com/IlyaFeoktistov/Rech/internal/lexer"
	"github.com/IlyaFeoktistov/Rech/internal/parser"
)

// fixModifierAgreement - модификаторы видимости/"статический"/"новый" в
// согласованной с типом форме ("публичное Строка" -> "публичная Строка"):
// компилятор на рассогласование только предупреждает, исправляет fmt.
func fixModifierAgreement(src string) (string, error) {
	toks, err := lexer.New(src).Tokenize()
	if err != nil {
		return "", err
	}
	fixes := parser.AgreementFixes(toks)
	if len(fixes) == 0 {
		return src, nil
	}
	lines := strings.Split(src, "\n")
	for i := len(fixes) - 1; i >= 0; i-- {
		f := fixes[i]
		line := []rune(lines[f.Tok.Line-1])
		start := f.Tok.Col - 1
		end := start + len([]rune(f.Tok.Value))
		if start < 0 || end > len(line) || string(line[start:end]) != f.Tok.Value {
			continue
		}
		lines[f.Tok.Line-1] = string(line[:start]) + f.Want + string(line[end:])
	}
	return strings.Join(lines, "\n"), nil
}
