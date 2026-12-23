package lsp

import (
	"errors"
	"strings"

	"github.com/IlyaFeoktistov/Rech/internal/diagnostics"
	"github.com/IlyaFeoktistov/Rech/internal/semantic"
)

// warningDiagnostics - предупреждения компилятора (рассогласованный
// модификатор, "\n" в обычных кавычках) на строках документа. Недостижимый
// код показывает unreachableDiagnostics - здесь он пропускается. Без IR -
// предупреждения разбора.
func (d *doc) warningDiagnostics() []Diagnostic {
	var ws []error
	switch {
	case d.irProg != nil:
		ws = d.irProg.Warnings
	case d.astProg != nil:
		ws = d.astProg.Warnings
	}
	lines := strings.Split(d.text, "\n")
	var out []Diagnostic
	for _, w := range ws {
		var dg *diagnostics.Diagnostic
		if !errors.As(w, &dg) || strings.HasSuffix(dg.Message, semantic.UnreachableMessage) || !d.isOwnFile(dg.Pos.File) {
			continue
		}
		line := dg.Pos.Line
		if line < 1 || line > len(lines) {
			continue
		}
		msg := dg.Message
		if dg.Hint != "" {
			msg += " (" + dg.Hint + ")"
		}
		col, length := dg.Pos.Col, 0
		if col < 1 {
			start, end := trimmedRuneRange([]rune(lines[line-1]))
			col, length = start+1, end-start
		} else if i := d.tokenIndexAt(line, col); i >= 0 {
			length = len([]rune(d.tokens[i].Value))
		}
		out = append(out, Diagnostic{Line: line, Col: col, Len: length, Message: msg, Severity: warningSeverity})
	}
	return out
}
