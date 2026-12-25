package semantic

import (
	"github.com/IlyaFeoktistov/Rech/internal/ast"
	"github.com/IlyaFeoktistov/Rech/internal/ir"
)

// analyzeTernaryExpr - "условие ? тогда : иначе": условие - Логическое,
// ветви - одного типа или числа, приводимые к общему типу по правилу
// арифметики (числовая константа принимает тип другой ветви); результат
// получает этот тип.
func analyzeTernaryExpr(sc *ctx, e *ast.TernaryExpr) (ir.Expr, error) {
	cond, err := analyzeExpr(sc, e.Cond)
	if err != nil {
		return nil, err
	}
	cond = maybeUnwrapNarrowed(sc, cond)
	if typ := ir.TypeOf(cond); typ != ir.TypeBool {
		return nil, errAtLine(e.Line, CodeSemanticOther, "условие тернарного оператора \"? :\" должно быть логическим, получено %s", typ)
	}

	then, err := analyzeExpr(sc, e.Then)
	if err != nil {
		return nil, err
	}
	then = maybeUnwrapNarrowed(sc, then)

	elseVal, err := analyzeExpr(sc, e.Else)
	if err != nil {
		return nil, err
	}
	elseVal = maybeUnwrapNarrowed(sc, elseVal)

	then, elseVal, err = unifyTernaryBranches(then, elseVal, e.Line)
	if err != nil {
		return nil, err
	}
	thenType := ir.TypeOf(then)

	return &ir.TernaryExpr{Cond: cond, Then: then, Else: elseVal, Type: thenType}, nil
}

// unifyTernaryBranches - ветви "? :" одного типа: числовая константа
// принимает тип другой ветви, иначе обе приводятся к общему числовому типу.
func unifyTernaryBranches(then, elseVal ir.Expr, line int) (ir.Expr, ir.Expr, error) {
	thenType, elseType := ir.TypeOf(then), ir.TypeOf(elseVal)
	if thenType == elseType {
		return then, elseVal, nil
	}
	if c, ok, err := coerceNumericConst(then, elseType, line); err != nil {
		return nil, nil, err
	} else if ok {
		return c, elseVal, nil
	}
	if c, ok, err := coerceNumericConst(elseVal, thenType, line); err != nil {
		return nil, nil, err
	} else if ok {
		return then, c, nil
	}
	common, ok, err := commonNumericType(thenType, elseType)
	if !ok {
		return nil, nil, errAtLine(line, CodeSemanticOther, "ветви тернарного оператора \"? :\" должны быть одного типа или числами - \"тогда\" %s, \"иначе\" %s", thenType, elseType)
	}
	if err != nil {
		return nil, nil, errAtLine(line, CodeSemanticOther, "ветви тернарного оператора \"? :\": %v", err)
	}
	if thenType != common {
		then = &ir.CastExpr{Value: then, To: common}
	}
	if elseType != common {
		elseVal = &ir.CastExpr{Value: elseVal, To: common}
	}
	return then, elseVal, nil
}
