package lsp

import (
	"fmt"

	"github.com/IlyaFeoktistov/Rech/internal/parser"
)

// Быстрое исправление рассогласованного модификатора: видимость/"статический"
// перед "Тип имя" (поле, переменная модуля) и "новый" перед типом
// согласуются с типом (parser.ModifierFormFor - те же правила, что
// проверяет компилятор). Ищется по токенам, а не по диагностике: парсер
// сообщает только первое рассогласование, а исправить можно все сразу.

// agreementFixes - все рассогласованные модификаторы документа по порядку.
func (d *doc) agreementFixes() []parser.AgreementFix { return parser.AgreementFixes(d.tokens) }

// agreementCodeActions - quick fix'ы согласования для строк [reqStart,
// reqEnd] (1-индексные) и, если рассогласований в файле больше одного,
// одно действие "исправить все".
func (d *doc) agreementCodeActions(uri string, reqStart, reqEnd int) []any {
	fixes := d.agreementFixes()
	var out []any
	for _, f := range fixes {
		if f.Tok.Line < reqStart || f.Tok.Line > reqEnd {
			continue
		}
		out = append(out, quickFixJSON(uri, fmt.Sprintf("Согласовать: %q", f.Want),
			f.Tok.Line, f.Tok.Col-1, f.Tok.Line, f.Tok.Col-1+len([]rune(f.Tok.Value)), f.Want))
	}
	if len(fixes) > 1 && len(out) > 0 {
		edits := make([]any, len(fixes))
		for i, f := range fixes {
			edits[i] = textEditJSON(f.Tok.Line, f.Tok.Col-1, f.Tok.Line, f.Tok.Col-1+len([]rune(f.Tok.Value)), f.Want)
		}
		out = append(out, map[string]any{
			"title": fmt.Sprintf("Согласовать все модификаторы в файле (%d)", len(fixes)),
			"kind":  "quickfix",
			"edit":  map[string]any{"changes": map[string]any{uri: edits}},
		})
	}
	return out
}
