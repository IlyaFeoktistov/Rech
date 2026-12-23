package parser

import (
	"errors"

	"github.com/IlyaFeoktistov/Rech/internal/diagnostics"
)

// softAgree - рассогласованный по роду/числу модификатор ("публичное
// Строка", "новая Пользователь") - предупреждение, не ошибка: смысл
// модификатора от формы не зависит, rech fmt и редактор при сохранении
// ставят согласованную форму сами. err == nil - ничего.
func (p *Parser) softAgree(err error) {
	if err == nil {
		return
	}
	var d *diagnostics.Diagnostic
	if errors.As(err, &d) {
		d.Severity = diagnostics.Warning
	}
	p.warnings = append(p.warnings, err)
}
