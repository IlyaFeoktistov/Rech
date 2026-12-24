package semantic

import (
	"github.com/IlyaFeoktistov/Rech/internal/ir"
)

// jsonContainsAny - в t (поля сущности, элементы коллекций) есть
// Значение: тогда "сериализовать JSON" выбирает сериализацию по
// настоящему типу содержимого во время исполнения.
func jsonContainsAny(entities map[string]entitySig, t ir.Type, seen map[string]bool) bool {
	switch t.Kind {
	case ir.KindAny:
		return true
	case ir.KindNullable:
		return jsonContainsAny(entities, entities[t.Entity].ElemType, seen)
	case ir.KindEntity:
		if seen[t.Entity] {
			return false
		}
		seen[t.Entity] = true
		sig := entities[t.Entity]
		if sig.IsList || sig.IsDict {
			return jsonContainsAny(entities, sig.ElemType, seen)
		}
		for _, ft := range sig.FieldTypes {
			if jsonContainsAny(entities, ft, seen) {
				return true
			}
		}
	}
	return false
}

// jsonAnyTypes - ir.Program.JSONAnyTypes: из типов, которые программа
// заворачивает в Значение (цели рефлексии), те, что переводятся в JSON.
func (a *Analyzer) jsonAnyTypes() []ir.Type {
	if !a.usesJSONAny {
		return nil
	}
	var out []ir.Type
	for _, t := range a.reflectTargets.order {
		if t.Kind != ir.KindEntity {
			continue
		}
		if structCompatible(a.entities, t, nil, "JSON", false) == nil {
			out = append(out, t)
		}
	}
	return out
}
