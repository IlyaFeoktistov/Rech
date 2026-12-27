package semantic

import (
	"fmt"

	"github.com/IlyaFeoktistov/Rech/internal/ast"
	"github.com/IlyaFeoktistov/Rech/internal/diagnostics"
	"github.com/IlyaFeoktistov/Rech/internal/ir"
)

// resolvePointerTypeName резолвит "Указатель<T>" - лениво синтезирует
// entitySig с IsPointer/ElemType при первой встрече конкретной
// инстанциации, тем же принципом мемоизации, что и resolveNullableTypeName/
// resolveGenericTypeName. argName - уже отделённый parseGenericTypeName
// аргумент внутри "<...>" (тем же способом, что и у Список<T>/Стопка<T>/
// Очередь<T> - единственного типового аргумента).
func resolvePointerTypeName(entities map[string]entitySig, methods map[string]map[string]funcSig, aliases map[string]string, interfaces map[string]interfaceSig, enums map[string]map[string]int64, name, argName string) (ir.Type, error) {
	inner, err := resolveTypeName(entities, methods, aliases, interfaces, enums, argName)
	if err != nil {
		return ir.TypeUnknown, diagnostics.Wrap(err, "тип назначения %q в %q", argName, name)
	}
	if inner.Kind == ir.KindNullable {
		return ir.TypeUnknown, errNoPos(CodePointer, "%q: указатель на nullable-тип (\"?Тип\") не поддержан", name)
	}
	if _, exists := entities[name]; !exists {
		entities[name] = entitySig{IsPointer: true, ElemType: inner}
	}
	return ir.Type{Kind: ir.KindPointer, Entity: name}, nil
}

// pointerInner возвращает внутренний Тип у уже резолвленного "Указатель<T>"
// t (t.Kind == KindPointer) - тем же принципом, что nullableInner.
func pointerInner(sc *ctx, t ir.Type) ir.Type {
	return sc.entities[t.Entity].ElemType
}

// pointerTypeFor резолвит "Указатель<T>" по уже известному T (не по
// строке из исходника - вызывающая сторона уже знает T как ir.Type,
// например тип переменной/поля/элемента списка, у которого берут адрес) -
// собирает каноническое имя тем же способом, что и любая другая generic-
// инстанциация ("Шаблон<Аргумент>", parseGenericTypeName/
// resolveGenericTypeName), поэтому resolvePointerTypeName её узнаёт.
func pointerTypeFor(sc *ctx, inner ir.Type) (ir.Type, error) {
	name := fmt.Sprintf("Указатель<%s>", inner.String())
	return resolvePointerTypeName(sc.entities, sc.methods, sc.aliases, sc.interfaces, sc.enums, name, inner.String())
}

// analyzeAddressOfExpr разбирает "&получатель.поле"/"&получатель[индекс]"
// (см. ast.AddressOfExpr - простое "&имя" остаётся FuncRefExpr, сюда не
// попадает). Получатель - обязательно уже объявленная переменная/параметр
// (простое имя, без своей цепочки "." - та же граница, что и везде у
// однократного доступа к полю/индексу).
func analyzeAddressOfExpr(sc *ctx, e *ast.AddressOfExpr) (ir.Expr, error) {
	recvType, ok := sc.lookup(e.Receiver)
	if !ok {
		return nil, errAtLine(e.Line, CodeNameResolution, "%q не объявлено", e.Receiver)
	}
	receiver := &ir.Identifier{Name: e.Receiver, Type: recvType}

	if e.Field != "" {
		if recvType.Kind != ir.KindEntity {
			return nil, errAtLine(e.Line, CodePointer, "нельзя взять адрес поля %q - тип %s не сущность", e.Field, recvType)
		}
		sig := sc.entities[recvType.Entity]
		idx := sig.fieldIndex(e.Field)
		if idx == -1 {
			return nil, errAtLine(e.Line, CodeNameResolution, "у сущности %q нет поля %q", recvType.Entity, e.Field)
		}
		if err := checkFieldVisibility(sc, recvType.Entity, e.Field, sig.FieldVisibility[idx], e.Line); err != nil {
			return nil, err
		}
		fieldType := sig.FieldTypes[idx]
		ptrType, err := pointerTypeFor(sc, fieldType)
		if err != nil {
			return nil, diagnostics.WithPos(err, diagnostics.Position{File: currentFile, Line: e.Line})
		}
		fieldAccess := &ir.FieldAccess{Receiver: receiver, Field: e.Field, Type: fieldType}
		if len(e.Indices) > 0 {
			return addressOfElement(sc, fieldAccess, e.Indices, e.Line)
		}
		return &ir.AddressOfExpr{Receiver: fieldAccess, Type: ptrType, Line: e.Line}, nil
	}

	if e.Index != nil && (recvType.Kind == ir.KindPointer || recvType.Kind == ir.KindArray) {
		return addressOfElement(sc, receiver, append([]ast.Expr{e.Index}, e.Indices...), e.Line)
	}
	if e.Index != nil && len(e.Indices) > 0 {
		return nil, errAtLine(e.Line, CodePointer, "адрес вложенного элемента \"&%s[...][...]\" есть только у массивов T[N] и указателей, получен %s", e.Receiver, recvType)
	}
	if e.Index != nil {
		sig, ok := sc.entities[recvType.Entity]
		if recvType.Kind != ir.KindEntity || !ok || !sig.IsList {
			return nil, errAtLine(e.Line, CodePointer, "\"&%s[...]\" применимо только к Список<T>/Указатель<T>, получен %s", e.Receiver, recvType)
		}
		index, err := analyzeExpr(sc, e.Index)
		if err != nil {
			return nil, err
		}
		index = maybeUnwrapNarrowed(sc, index)
		if it := ir.TypeOf(index); it != ir.TypeInt {
			return nil, errAtLine(e.Line, CodePointer, "индекс \"&%s[...]\" должен быть типа Целое, получен %s", e.Receiver, it)
		}
		elemType := sig.ElemType
		ptrType, err := pointerTypeFor(sc, elemType)
		if err != nil {
			return nil, diagnostics.WithPos(err, diagnostics.Position{File: currentFile, Line: e.Line})
		}
		elemRef := &ir.ListElementRef{Receiver: receiver, Index: index, CollectionName: recvType.Entity, Type: elemType, Line: e.Line}
		return &ir.AddressOfExpr{Receiver: elemRef, Type: ptrType, Line: e.Line}, nil
	}

	// Не должно происходить - парсер строит AddressOfExpr только когда
	// сразу после имени следует "."/"[" (см. parser.parseAddressOf), голое
	// "&имя" остаётся FuncRefExpr.
	return nil, errAtLine(e.Line, CodePointer, "некорректный \"&%s\"", e.Receiver)
}

// addressOfElement - "&база[i][j]..." по массивам T[N] и указателям:
// адрес элемента массива - AddressOfExpr над ArrayIndexExpr (база -
// место хранения, не копия), элемента по указателю - PointerOffsetExpr.
func addressOfElement(sc *ctx, base ir.Expr, indices []ast.Expr, line int) (ir.Expr, error) {
	cur := base
	for _, idx := range indices {
		switch t := ir.TypeOf(cur); t.Kind {
		case ir.KindArray:
			el, err := analyzeArrayIndex(sc, cur, idx, line)
			if err != nil {
				return nil, err
			}
			cur = el
		case ir.KindPointer:
			addr, err := pointerElementAddr(sc, cur, idx, line)
			if err != nil {
				return nil, err
			}
			cur = &ir.DerefExpr{Value: addr, Type: pointerInner(sc, t), Line: line}
		default:
			if sig, ok := sc.entities[t.Entity]; ok && t.Kind == ir.KindEntity && sig.IsList {
				return nil, errAtLine(line, CodePointer, "адрес элемента %s после поля или другого индекса не берётся: \"&сп[i]\" у списка - только прямо у переменной или параметра", t).
					WithHint("положите список в переменную (переменная сп = ...) и возьмите \"&сп[i]\"")
			}
			return nil, errAtLine(line, CodePointer, "\"&...[...]\" после поля или другого индекса применимо только к массиву T[N] и Указатель<T>, получен %s", t)
		}
	}
	if d, ok := cur.(*ir.DerefExpr); ok {
		return d.Value, nil
	}
	el := cur.(*ir.ArrayIndexExpr)
	if !isArrayLvalue(sc, el.Array) {
		return nil, errAtLine(line, CodeArray, "адрес элемента массива: массив - значение, адрес есть только у элемента переменной, поля или элемента массива")
	}
	ptrType, err := pointerTypeFor(sc, el.Type)
	if err != nil {
		return nil, diagnostics.WithPos(err, diagnostics.Position{File: currentFile, Line: line})
	}
	return &ir.AddressOfExpr{Receiver: el, Type: ptrType, Line: line}, nil
}

// analyzeDerefExpr разбирает "*значение" - чтение через "Указатель<T>".
func analyzeDerefExpr(sc *ctx, e *ast.DerefExpr) (ir.Expr, error) {
	value, err := analyzeExpr(sc, e.Value)
	if err != nil {
		return nil, err
	}
	value = maybeUnwrapNarrowed(sc, value)
	typ := ir.TypeOf(value)
	if typ.Kind != ir.KindPointer {
		return nil, errAtLine(e.Line, CodePointer, "\"*\" применимо только к \"Указатель<T>\", получен %s", typ)
	}
	return &ir.DerefExpr{Value: value, Type: pointerInner(sc, typ), Line: e.Line}, nil
}

// analyzeDerefAssignStmt разбирает "*указатель = значение" - запись через
// "Указатель<T>".
func analyzeDerefAssignStmt(sc *ctx, s *ast.DerefAssignStmt) (ir.Stmt, error) {
	pointer, err := analyzeExpr(sc, s.Pointer)
	if err != nil {
		return nil, err
	}
	pointer = maybeUnwrapNarrowed(sc, pointer)
	typ := ir.TypeOf(pointer)
	if typ.Kind != ir.KindPointer {
		return nil, errAtLine(s.Line, CodePointer, "\"*<...> = значение\" применимо только к \"Указатель<T>\", получен %s", typ)
	}
	inner := pointerInner(sc, typ)
	value, err := coerceExpr(sc, s.Value, inner)
	if err != nil {
		return nil, err
	}
	if vt := ir.TypeOf(value); !isAssignable(sc.entities, sc.interfaces, vt, inner) {
		return nil, errAtLine(s.Line, CodePointer, "через указатель на %s нельзя записать значение типа %s", inner, vt)
	}
	return &ir.DerefAssignStmt{Pointer: pointer, Value: value, Line: s.Line}, nil
}
