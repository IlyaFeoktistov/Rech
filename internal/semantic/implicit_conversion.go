// Неявные преобразования там, где ожидаемый тип известен (аргумент
// функции/метода/конструктора, объявление с типом, присваивание переменной
// или полю, "вернуть", элемент литерала списка):
//   - расширение числа по правилу арифметики: x подходит туда, где ждут T,
//     если общий тип x и T в выражении (commonNumericType) - сам T.
//     "Целое32" -> "Целое", "Байт" -> "Целое16", "Натуральное32" ->
//     "Целое64", целое -> "Дробное"/"Действительное"/"Десятичное",
//     "Дробное" -> "Действительное". Сужения нет, как и смешения
//     "Целое64"/"Натуральное64" и "Действительное"/"Десятичное";
//   - заворачивание в "Значение" любого значения, кроме
//     интерфейсно-типизированного (см. boxAny).
package semantic

import (
	"github.com/IlyaFeoktistov/Rech/internal/ir"
)

// anyTypeResolved - тип "Значение" встретился в текущем анализе хотя бы
// как имя типа (параметр, поле, "Список<Значение>") - рантайм "Значение"
// нужен программе, даже если ни одно значение в него не заворачивается.
var anyTypeResolved bool

// widensImplicitly - можно ли число типа from неявно передать туда, где
// ждут to.
func widensImplicitly(from, to ir.Type) bool {
	if from == to {
		return false
	}
	common, ok, err := commonNumericType(from, to)
	return ok && err == nil && common == to
}

// implicitConvert - value (тип from) неявно приведённое к target
// (не nullable - заворачивание в "?Тип" делают вызывающие). ok=false -
// преобразования нет, value возвращается как есть.
func implicitConvert(sc *ctx, value ir.Expr, from, target ir.Type, line int) (ir.Expr, bool, error) {
	if target == ir.TypeAny && from != ir.TypeAny {
		boxed, err := boxAny(sc, value, line)
		return boxed, err == nil, err
	}
	if widensImplicitly(from, target) {
		return &ir.CastExpr{Value: value, To: target}, true, nil
	}
	return value, false, nil
}

// boxAny - value, завёрнутое в "Значение". Разрешено для ЛЮБОГО типа
// (примитив, сущность, структура, коллекция), кроме интерфейсно-
// типизированного выражения: дескриптор завёрнутого значения всегда
// принадлежит конкретной сущности (internal/backend/cbackend/reflect.go,
// ensureInterface), а интерфейсное значение в рантайме - голый "void *" без
// тега типа (ctx.receiverIsPointer, vtable.go), и какая сущность за ним
// стоит, узнать неоткуда. Обход - завернуть конкретное значение до того, как
// оно станет интерфейсным. Распаковка - "значение как Тип" (analyzeAsExpr).
func boxAny(sc *ctx, value ir.Expr, line int) (ir.Expr, error) {
	from := ir.TypeOf(value)
	if from.Kind == ir.KindInterface {
		return nil, errAtLine(line, CodeTypeMismatch, "нельзя боксировать в \"Значение\" интерфейсно-типизированное выражение (%s) - боксируйте конкретное значение до того, как оно станет %s", from, from)
	}
	if from.Kind == ir.KindNullable {
		from = nullableInner(sc, from)
	}
	sc.a.markUsesReflection()
	if from.Kind == ir.KindEntity {
		sc.a.registerReflectTarget(from)
	}
	return &ir.CastExpr{Value: value, To: ir.TypeAny}, nil
}

// nothingAsAny - "Ничто" там, где ожидается "Значение": пустое "Значение",
// то же, что даёт заворачивание "?Тип" со значением "Ничто".
func nothingAsAny(sc *ctx, line int) (ir.Expr, error) {
	nt, err := resolveNullableTypeName(sc.entities, sc.methods, sc.aliases, sc.interfaces, sc.enums, "?"+ir.TypeInt.String())
	if err != nil {
		return nil, err
	}
	return boxAny(sc, &ir.NullLiteral{Type: nt, Line: line}, line)
}
