package semantic

import (
	"fmt"

	"github.com/IlyaFeoktistov/Rech/internal/ast"
	"github.com/IlyaFeoktistov/Rech/internal/ir"
)

// Безопасный доступ "получатель?.поле"/"получатель?.метод(...)": получатель
// типа "?T" вычисляется один раз; при Ничто результат - Ничто (метод не
// вызывается, аргументы не вычисляются), иначе - поле/результат метода,
// завёрнутый в "?F" (уже nullable F остаётся как есть). Своего узла IR нет:
// выражение сводится к ir.NullBindExpr + ir.TernaryExpr, инструкция - к
// "если получатель != Ничто { получатель.метод(...) }".

// safeReceiverName - имя, под которым внутри анализа доступа виден уже
// развёрнутый получатель (ctx.safeReceiver); "?" не бывает в именах
// программы, совпасть с переменной оно не может.
func safeReceiverName(id int) string {
	return fmt.Sprintf("?.%d", id)
}

// safeStmtVar - временная переменная получателя инструкции "x?.метод(...)".
func safeStmtVar(id int) string {
	return fmt.Sprintf("_получатель_вызова_%d", id)
}

// safeAccessParts - получатель e и копия e с обычной "." и получателем
// recv; ok=false - e не "?.".
func safeAccessParts(e ast.Expr) (receiver ast.Expr, plain func(recv ast.Expr) ast.Expr, member string, line int, ok bool) {
	switch v := e.(type) {
	case *ast.FieldAccess:
		if !v.Safe {
			return nil, nil, "", 0, false
		}
		return v.Receiver, func(recv ast.Expr) ast.Expr {
			c := *v
			c.Safe, c.Receiver = false, recv
			return &c
		}, v.Field, v.Line, true
	case *ast.MethodCallExpr:
		if !v.Safe {
			return nil, nil, "", 0, false
		}
		return v.Receiver, func(recv ast.Expr) ast.Expr {
			c := *v
			c.Safe, c.Receiver = false, recv
			return &c
		}, v.Method, v.Line, true
	}
	return nil, nil, "", 0, false
}

// analyzeSafeReceiver - получатель "?." (обязан быть "?T").
func analyzeSafeReceiver(sc *ctx, recv ast.Expr, member string, line int) (ir.Expr, error) {
	value, err := analyzeExpr(sc, recv)
	if err != nil {
		return nil, err
	}
	value = maybeUnwrapNarrowed(sc, value)
	if typ := ir.TypeOf(value); typ.Kind != ir.KindNullable {
		return nil, errAtLine(line, CodeNullable, "\"?.\" применим только к значению nullable-типа (\"?Тип\"), а здесь %s - Ничто быть не может", typ).
			WithHint("здесь достаточно \".\": \".%s\"", member)
	}
	return value, nil
}

// analyzeSafeAccessExpr - "?." как выражение (см. описание в начале файла).
func analyzeSafeAccessExpr(sc *ctx, e ast.Expr) (ir.Expr, error) {
	recvAST, plain, member, line, _ := safeAccessParts(e)
	recv, err := analyzeSafeReceiver(sc, recvAST, member, line)
	if err != nil {
		return nil, err
	}
	recvType := ir.TypeOf(recv)
	sc.a.nullBindCounter++
	id := sc.a.nullBindCounter
	var bind *ir.NullBindExpr
	ref := recv
	if !sideEffectFree(recvAST) {
		bind = &ir.NullBindExpr{ID: id, Value: recv, Line: line}
		ref = &ir.NullBoundRef{ID: id, Type: recvType}
	}
	name := safeReceiverName(id)
	if sc.a.safeReceivers == nil {
		sc.a.safeReceivers = map[string]ir.Expr{}
	}
	sc.a.safeReceivers[name] = &ir.NullUnwrapExpr{Value: ref, Type: nullableInner(sc, recvType), Line: line}
	then, err := analyzeExpr(sc, plain(&ast.Identifier{Name: name, Line: line}))
	delete(sc.a.safeReceivers, name)
	if err != nil {
		return nil, err
	}
	resultType := ir.TypeOf(then)
	if resultType.Kind != ir.KindNullable {
		resultType, err = resolveNullableTypeName(sc.entities, sc.methods, sc.aliases, sc.interfaces, sc.enums, "?"+resultType.String())
		if err != nil {
			return nil, atLine(err, line)
		}
		then = &ir.NullWrapExpr{Value: then, Type: resultType, Line: line}
	}
	cond := &ir.NullCheckExpr{Value: ref, IsNot: true, Line: line}
	var result ir.Expr = &ir.TernaryExpr{Cond: cond, Then: then, Else: &ir.NullLiteral{Type: resultType, Line: line}, Type: resultType}
	if bind != nil {
		bind.Body, bind.Type = result, resultType
		result = bind
	}
	return result, nil
}

// analyzeSafeCallStmt - "получатель?.метод(...)" отдельной инструкцией:
// метод может быть и без результата.
func analyzeSafeCallStmt(sc *ctx, e *ast.MethodCallExpr, line int) (ir.Stmt, error) {
	recv, err := analyzeSafeReceiver(sc, e.Receiver, e.Method, e.Line)
	if err != nil {
		return nil, err
	}
	sc.push()
	defer sc.pop()
	sc.a.nullBindCounter++
	name := safeStmtVar(sc.a.nullBindCounter)
	if err := sc.declare(name, ir.TypeOf(recv)); err != nil {
		return nil, atLine(err, line)
	}
	ref := &ast.Identifier{Name: name, Line: e.Line}
	call := *e
	call.Safe, call.Receiver = false, ref
	ifStmt, err := analyzeStmt(sc, &ast.IfStmt{
		Cond: &ast.BinaryExpr{Op: "!=", Left: ref, Right: &ast.NullLiteral{Line: e.Line}, Line: e.Line},
		Then: []ast.Stmt{&ast.ExprStmt{MethodCall: &call, Line: line}},
		Line: line,
	})
	if err != nil {
		return nil, err
	}
	return &ir.BlockStmt{
		Body: []ir.Stmt{&ir.VarDecl{Name: name, Value: recv, Line: line}, ifStmt},
		Line: line,
	}, nil
}

// nullableMemberHint - подсказка к "." на значении "?T": читать через "?.".
func nullableMemberHint(recv ast.Expr, typ ir.Type, member string) string {
	if _, isIndex := recv.(*ast.IndexExpr); isIndex {
		return fmt.Sprintf("индексация \"[...]\" даёт %s: читайте через \"?.\" (\"м[i]?.%s\", Ничто за границей) или через \"получить(...)\" (паника за границей)", typ, member)
	}
	return fmt.Sprintf("значение типа %s может быть Ничто: используйте \"?.%s\" (при Ничто результат - Ничто) или проверьте \"!= Ничто\"", typ, member)
}
