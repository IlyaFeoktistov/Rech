// "новая Сущность(поле: значение, ...)" у ссылочной сущности без явного
// конструктора: поля, которые не названы, получают значения по умолчанию,
// как у "новая Сущность()"; видимость и тип поля проверяются так же, как
// у присваивания "объект.поле = значение".
package semantic

import (
	"fmt"
	"strings"

	"github.com/IlyaFeoktistov/Rech/internal/ast"
	"github.com/IlyaFeoktistov/Rech/internal/ir"
)

func analyzeNewExprFieldInits(sc *ctx, e *ast.NewExpr, sig entitySig) (ir.Expr, error) {
	inits := make([]ir.FieldInit, len(e.FieldNames))
	seen := make(map[string]bool, len(e.FieldNames))
	for i, name := range e.FieldNames {
		idx := sig.fieldIndex(name)
		if idx == -1 {
			d := errAtLine(e.Line, CodeNameResolution, "у сущности %q нет поля %q", e.Type, name)
			if hint := suggestNameHint(name, sig.FieldNames); hint != "" {
				d.WithHint("%s", hint)
			}
			return nil, d
		}
		if seen[name] {
			return nil, errAtLine(e.Line, CodeDuplicateDecl, "поле %q сущности %q указано более одного раза", name, e.Type)
		}
		seen[name] = true
		if err := checkFieldVisibility(sc, e.Type, name, sig.FieldVisibility[idx], e.Line); err != nil {
			return nil, err
		}
		value, err := coerceExpr(sc, e.Args[i], sig.FieldTypes[idx])
		if err != nil {
			return nil, err
		}
		if vt := ir.TypeOf(value); !isAssignable(sc.entities, sc.interfaces, vt, sig.FieldTypes[idx]) {
			return nil, errAtLine(e.Line, CodeExprCheck, "поле %q сущности %q должно быть типа %s, получено %s", name, e.Type, sig.FieldTypes[idx], vt)
		}
		inits[i] = ir.FieldInit{Field: name, Value: value}
	}
	return &ir.NewExpr{Entity: e.Type, FieldInits: inits}, nil
}

// fieldInitHint - пример "новая Сущность(поле: ..., ...)" по первым полям.
func (a *Analyzer) fieldInitHint(entity string, sig entitySig) string {
	n := min(len(sig.FieldNames), 2)
	parts := make([]string, n)
	for i := range n {
		parts[i] = sig.FieldNames[i] + ": ..."
	}
	return fmt.Sprintf("%s %s(%s)", a.newWordFor(entity), entity, strings.Join(parts, ", "))
}

// fieldInitValues - значения из FieldInits по порядку.
func fieldInitValues(inits []ir.FieldInit) []ir.Expr {
	out := make([]ir.Expr, len(inits))
	for i, fi := range inits {
		out[i] = fi.Value
	}
	return out
}
