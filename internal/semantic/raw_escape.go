package semantic

import (
	"strings"

	"github.com/IlyaFeoktistov/Rech/internal/ast"
	"github.com/IlyaFeoktistov/Rech/internal/diagnostics"
)

// rawEscapes - пары, которые в "..." остаются двумя символами, хотя по
// привычке из других языков пишутся как перевод строки/табуляция.
var rawEscapes = []string{`\n`, `\t`, `\r`}

// warnRawEscape - предупреждение RECH3710 на "\n" в обычных кавычках:
// строка целиком из таких пар ("\n", "\r\n") или кончается на одну из них
// ("текст\n"). Середина строки не проверяется - так пишутся пути Windows
// ("C:\new\temp").
func (a *Analyzer) warnRawEscape(e *ast.StringLiteral) {
	rest := e.Value
	onlyEscapes := rest != ""
	for rest != "" {
		matched := false
		for _, esc := range rawEscapes {
			if strings.HasPrefix(rest, esc) {
				rest = rest[len(esc):]
				matched = true
				break
			}
		}
		if !matched {
			onlyEscapes = false
			break
		}
	}
	endsWith := false
	for _, esc := range rawEscapes {
		endsWith = endsWith || strings.HasSuffix(e.Value, esc)
	}
	if !onlyEscapes && !endsWith {
		return
	}
	pos := diagnostics.Position{File: currentFile, Line: e.Line}
	if a.warnedAt[pos] {
		return
	}
	if a.warnedAt == nil {
		a.warnedAt = map[diagnostics.Position]bool{}
	}
	a.warnedAt[pos] = true
	d := errAtLine(e.Line, CodeRawEscape, "в \"...\" экранирований нет: \"%s\" - обратная косая черта и буква остаются двумя символами, это не перевод строки", e.Value).
		WithHint("перевод строки пишется в обратных кавычках: `%s`", e.Value)
	d.Severity = diagnostics.Warning
	a.warnings = append(a.warnings, d)
}
