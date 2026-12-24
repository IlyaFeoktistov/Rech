package cbackend

import (
	"fmt"
	"strings"

	"github.com/IlyaFeoktistov/Rech/internal/ir"
)

// registerStructEqEntity добавляет name (и рекурсивно - каждую вложенную
// "структуру" полем, транзитивно) в ctx.structEqEntities - см. её package
// doc (ir_generator.go) про то, почему это множество, а не "генерируем для
// всех структур программы" (как showFuncs/usesShow) - semantic
// (structFieldsEquatable) проверяет ТОЛЬКО реально сравниваемую "=="
// структуру и её вложенные структуры-поля, транзитивно - та же граница
// здесь, той же рекурсией по тем же полям (Fields, не FieldTypes - ctx.
// entities здесь уже *ir.Entity, не entitySig internal/semantic).
func registerStructEqEntity(ctx *irGenCtx, name string) {
	if ctx.structEqEntities == nil {
		ctx.structEqEntities = map[string]bool{}
	}
	if ctx.structEqEntities[name] {
		return
	}
	ctx.structEqEntities[name] = true
	ent, ok := ctx.entities[name]
	if !ok {
		return
	}
	for _, f := range ent.Fields {
		if f.Type.Kind == ir.KindEntity && !ctx.entityIsRef(f.Type.Entity) {
			registerStructEqEntity(ctx, f.Type.Entity)
		}
	}
}

// structEqFuncName - C-имя функции поле-в-поле сравнения "структуры" name
// для "=="/"!=" - тот же принцип именования, что и у
// showFuncName (show.go), отдельный префикс исключает коллизию с typedef'ом
// самой структуры и с C-функциями методов/показа.
func structEqFuncName(name string) string {
	return "rech_struct_eq_" + transliterate(name)
}

// generateIRStructEqFunc строит определение функции поле-в-поле сравнения
// "структуры" ent - semantic (structFieldsEquatable, internal/semantic/
// cast.go) уже гарантировал ДО кодогенерации, что КАЖДОЕ поле - один из
// трёх видов: Строка (strcmp), уже примитивный equatableTypes-тип (обычное
// "==", в т. ч. и сущность-ссылка полем - в C это указатель, "==" на нём
// уже identity-сравнение, отдельного случая не нужно) или вложенная
// "структура" (рекурсивный вызов ЕЁ собственной rech_struct_eq_..., см.
// structEqFuncName) - эта функция ничего не проверяет заново, только
// эмитирует уже разрешённый семантикой случай для каждого поля.
func generateIRStructEqFunc(ctx *irGenCtx, ent *ir.Entity) string {
	var sb strings.Builder
	cName := entityCName(ctx, ent.Name)
	fmt.Fprintf(&sb, "static bool %s(%s a, %s b) {\n", structEqFuncName(ent.Name), cName, cName)
	if len(ent.Fields) == 0 {
		// Структура без полей - равна сама себе безусловно (тот же случай,
		// что и у пустого класса в C#/Java - "истина" по умолчанию, не
		// ошибка компиляции самой функции из-за пустого "return true &&").
		sb.WriteString("    return true;\n}\n\n")
		return sb.String()
	}
	sb.WriteString("    return true")
	for _, f := range ent.Fields {
		fmt.Fprintf(&sb, "\n        && %s", structFieldEqExpr(ctx, f.Type, "a."+mangleField(f.Name), "b."+mangleField(f.Name)))
	}
	sb.WriteString(";\n}\n\n")
	return sb.String()
}

// structFieldEqExpr - C-выражение равенства значений a и b типа t (поля
// структуры): строки - по содержимому, вложенная структура - её функцией,
// Значение - rech_any_eq.
func structFieldEqExpr(ctx *irGenCtx, t ir.Type, a, b string) string {
	switch {
	case t == ir.TypeString:
		ctx.usesStrCmp = true
		return fmt.Sprintf("strcmp(%s, %s) == 0", a, b)
	case t.Kind == ir.KindEntity && !ctx.entityIsRef(t.Entity):
		return fmt.Sprintf("%s(%s, %s)", structEqFuncName(t.Entity), a, b)
	case t == ir.TypeDecimal:
		ctx.usesDecimal = true
		return fmt.Sprintf("rech_dec_cmp(%s, %s) == 0", a, b)
	case t.Kind == ir.KindAny:
		ctx.usesAnyEq = true
		return fmt.Sprintf("rech_any_eq(%s, %s)", a, b)
	default:
		return fmt.Sprintf("(%s == %s)", a, b)
	}
}
