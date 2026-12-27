package semantic

import (
	"fmt"

	"github.com/IlyaFeoktistov/Rech/internal/ast"
	"github.com/IlyaFeoktistov/Rech/internal/ir"
)

// Запись поля элемента коллекции - "сп[i].поле = значение",
// "м[i][j][k].поле = значение", "сп.получить(i).поле = значение" (то же
// для Словарь по ключу), в том числе через вложенные поля элемента
// ("сп[i].а.б = значение"). Элементы читаются через "получить" (выход
// индекса за границы/нет ключа - паника), а не безопасной индексацией.
// Разворачивается в
//
//	{ и1 = i; э1 = м.получить(и1); и2 = j; э2 = э1.получить(и2); ...
//	  эN.а.б.поле = значение; э(N-1).установить(иN, эN); ...; м.установить(и1, э1) }
//
// Обратная запись "установить" - только у элемента-структуры: структура -
// значение, и без неё запись ушла бы во временную копию элемента.

// elementLevel - один уровень цепочки: коллекция и индекс/ключ в ней.
type elementLevel struct {
	coll, index ast.Expr
}

// elementFieldTarget - recv - элемент (возможно вложенной) коллекции или
// цепочка полей от него: база цепочки (переменная/поле/результат вызова),
// уровни от внешнего к внутреннему, имена полей от элемента до получателя
// и признак элемента-структуры. ok == false - другой получатель.
func elementFieldTarget(sc *ctx, recv ast.Expr) (base ast.Expr, levels []elementLevel, path []string, isStruct, ok bool) {
	cur := recv
	for {
		fa, isField := cur.(*ast.FieldAccess)
		if !isField || fa.Static {
			break
		}
		path = append([]string{fa.Field}, path...)
		cur = fa.Receiver
	}
	for {
		switch r := cur.(type) {
		case *ast.IndexExpr:
			levels = append([]elementLevel{{r.Receiver, r.Index}}, levels...)
			cur = r.Receiver
			continue
		case *ast.MethodCallExpr:
			if r.Method == "получить" && len(r.Args) == 1 && !r.Static {
				levels = append([]elementLevel{{r.Receiver, r.Args[0]}}, levels...)
				cur = r.Receiver
				continue
			}
		}
		break
	}
	if len(levels) == 0 {
		return nil, nil, nil, false, false
	}
	baseIR, err := analyzeExpr(sc, cur)
	if err != nil {
		return nil, nil, nil, false, false
	}
	typ := ir.TypeOf(baseIR)
	for range levels {
		if typ.Kind == ir.KindPointer || typ.Kind == ir.KindArray {
			typ = sc.entities[typ.Entity].ElemType
			continue
		}
		sig, isEnt := sc.entities[typ.Entity]
		if typ.Kind != ir.KindEntity || !isEnt || !(sig.IsList || sig.IsDict) {
			return nil, nil, nil, false, false
		}
		typ = sig.ElemType
	}
	elem, isElemEnt := sc.entities[typ.Entity]
	if typ.Kind != ir.KindEntity || !isElemEnt {
		return nil, nil, nil, false, false
	}
	return cur, levels, path, elem.IsStruct, true
}

// analyzeElementFieldAssign - развёртка (см. package doc выше). У
// элемента-структуры база цепочки обязана быть переменной/полем: её
// выражение вычисляется дважды (получить/установить).
func analyzeElementFieldAssign(sc *ctx, s *ast.FieldAssign, base ast.Expr, levels []elementLevel, path []string, isStruct bool) (ir.Stmt, error) {
	if isStruct && !receiverAddressable(base) {
		return nil, errAtLine(s.Line, CodeStmtCheck, "запись поля %q элемента коллекции - коллекция должна быть переменной или полем, не результатом вызова", s.Field)
	}
	var stmts, writeBack []ast.Stmt
	var coll = base
	var elemID *ast.Identifier
	for _, lv := range levels {
		sc.a.elementAssignSeq++
		idxID := &ast.Identifier{Name: fmt.Sprintf("__индекс_%d", sc.a.elementAssignSeq), Line: s.Line}
		elemID = &ast.Identifier{Name: fmt.Sprintf("__элемент_%d", sc.a.elementAssignSeq), Line: s.Line}
		stmts = append(stmts,
			&ast.VarDecl{Name: idxID.Name, Value: lv.index, Line: s.Line},
			&ast.VarDecl{Name: elemID.Name, Value: &ast.MethodCallExpr{Receiver: coll, Method: "получить", Args: []ast.Expr{idxID}, Line: s.Line}, Line: s.Line})
		if isStruct {
			writeBack = append([]ast.Stmt{&ast.ExprStmt{MethodCall: &ast.MethodCallExpr{Receiver: coll, Method: "установить", Args: []ast.Expr{idxID, elemID}, Line: s.Line}, Line: s.Line}}, writeBack...)
		}
		coll = elemID
	}
	var recv ast.Expr = elemID
	for _, f := range path {
		recv = &ast.FieldAccess{Receiver: recv, Field: f, Line: s.Line}
	}
	value := s.Value
	// "м[i].поле += 1"/"м[i].поле++" - парсер строит значение
	// "<тот же получатель>.поле + 1": читаем поле временного элемента.
	if bin, ok := value.(*ast.BinaryExpr); ok {
		if fa, ok := bin.Left.(*ast.FieldAccess); ok && fa.Receiver == s.Receiver {
			copied := *bin
			copied.Left = &ast.FieldAccess{Receiver: recv, Field: fa.Field, Line: fa.Line}
			value = &copied
		}
	}
	stmts = append(stmts, &ast.FieldAssign{Receiver: recv, Field: s.Field, Value: value, Line: s.Line})
	stmts = append(stmts, writeBack...)
	sc.push()
	defer sc.pop()
	body := make([]ir.Stmt, 0, len(stmts))
	for _, st := range stmts {
		out, err := analyzeStmt(sc, st)
		if err != nil {
			return nil, err
		}
		body = append(body, out)
	}
	return &ir.BlockStmt{Body: body, Line: s.Line}, nil
}

// isCallResult - e - результат вызова (функции, метода, значения) или
// индексации: у структуры это копия.
func isCallResult(e ast.Expr) bool {
	switch e.(type) {
	case *ast.CallExpr, *ast.MethodCallExpr, *ast.CallValueExpr, *ast.IndexExpr:
		return true
	}
	return false
}
