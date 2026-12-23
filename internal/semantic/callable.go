package semantic

import (
	"fmt"
	"strings"

	"github.com/IlyaFeoktistov/Rech/internal/ast"
	"github.com/IlyaFeoktistov/Rech/internal/builtins"
	"github.com/IlyaFeoktistov/Rech/internal/diagnostics"
	"github.com/IlyaFeoktistov/Rech/internal/ir"
)

// splitCallableTypeString разбирает каноническую строку типа "Вызываемый"
// (см. ir.CallableType/ir.CallableTypeName - "Вызываемый<Целое, Строка>Целое",
// параметры через запятую внутри "<...>", тип результата сразу за
// закрывающей ">" без разделителя, пусто - без результата) на список
// строк-параметров и строку результата - "" false, если name вообще не
// начинается с "Вызываемый<" (не Callable-тип) или скобка не закрыта.
// Собственный разбор, не ParseGenericTypeNameMulti (types.go) - та функция
// требует, чтобы имя заканчивалось на ">" (обычный generic-механизм), а
// здесь после закрывающей "<...>" может идти ещё тип результата.
func splitCallableTypeString(name string) (params []string, result string, ok bool) {
	prefix := ir.CallableTypeName + "<"
	if !strings.HasPrefix(name, prefix) {
		return nil, "", false
	}
	rest := name[len(prefix):]
	depth := 1
	closeAt := -1
	for i := 0; i < len(rest); i++ {
		switch rest[i] {
		case '<':
			depth++
		case '>':
			depth--
			if depth == 0 {
				closeAt = i
			}
		}
		if closeAt >= 0 {
			break
		}
	}
	if closeAt < 0 {
		return nil, "", false
	}
	if paramsPart := rest[:closeAt]; paramsPart != "" {
		params = SplitTopLevelArgs(paramsPart)
	}
	return params, rest[closeAt+1:], true
}

// resolveCallableTypeName рекурсивно резолвит список типов-параметров и тип
// результата строки "Вызываемый<...>..." - общая часть между resolveTypeName
// (валидация на месте объявления параметра/поля/типа результата - вызывает
// это только затем, чтобы убедиться, что имя корректно, и построить
// ir.Type) и Analyzer.resolveCallableSig (полный разбор для
// Program.Callables, нужен backend'ам для кодогенерации).
func resolveCallableTypeName(entities map[string]entitySig, methods map[string]map[string]funcSig, aliases map[string]string, interfaces map[string]interfaceSig, enums map[string]map[string]int64, name string) (params []ir.Type, result *ir.Type, err error) {
	paramNames, resultName, ok := splitCallableTypeString(name)
	if !ok {
		return nil, nil, errNoPos(CodeNameResolution, "неизвестный тип %q", name)
	}
	params = make([]ir.Type, len(paramNames))
	for i, pn := range paramNames {
		t, err := resolveTypeName(entities, methods, aliases, interfaces, enums, pn)
		if err != nil {
			return nil, nil, diagnostics.Wrap(err, "параметр %d типа %q", i+1, name)
		}
		params[i] = t
	}
	if resultName != "" {
		t, err := resolveTypeName(entities, methods, aliases, interfaces, enums, resultName)
		if err != nil {
			return nil, nil, diagnostics.Wrap(err, "тип результата %q", name)
		}
		result = &t
	}
	return params, result, nil
}

// resolveCallableSig - то же самое, что resolveCallableTypeName, но поверх
// собственных карт Analyzer'а (a.entities и т.д. - к моменту вызова уже
// окончательно заполнены) и в форме ir.CallableSig - результат идёт прямо
// в Program.Callables (см. registerCallable).
func (a *Analyzer) resolveCallableSig(name string) (ir.CallableSig, error) {
	params, result, err := resolveCallableTypeName(a.entities, a.methods, a.aliases, a.interfaces, a.enums, name)
	if err != nil {
		return ir.CallableSig{}, err
	}
	return ir.CallableSig{Name: ir.CallableType(params, result).Entity, Params: params, Result: result}, nil
}

// registerCallable добавляет сигнатуру t (если t.Kind == KindCallable и она
// ещё не встречалась) в a.callableOrder - единый список, из которого в
// конце buildIR собирается Program.Callables. Вызывается из двух мест:
// напрямую в точке построения значения (analyzeFuncRefExpr/
// analyzeLambdaExpr - там сигнатура уже разобрана) и из top-level обхода
// сигнатур программы в buildIR (параметр/поле/тип результата, объявленный
// типа "Вызываемый", но без единого фактического значения такого типа,
// построенного где-либо в программе - без этого обхода backend не узнал бы,
// что структуру для него вообще нужно сгенерировать).
func (a *Analyzer) registerCallable(t ir.Type) error {
	// Задача - сигнатурой того, что запущено (ir.TaskType): backend'ам
	// нужна эта сигнатура, чтобы построить структуру задачи.
	if t.Kind == ir.KindTask && t.Entity != "" {
		t = ir.Type{Kind: ir.KindCallable, Entity: t.Entity}
	}
	if t.Kind != ir.KindCallable || a.callablesSeen[t.Entity] {
		return nil
	}
	// Помечено ДО разбора собственных параметров/результата - защита от
	// бесконечной рекурсии у само-ссылающейся сигнатуры (в общем случае
	// цепочка "Вызываемый<Вызываемый<...>...>..." конечна, но не обязана
	// быть неглубокой).
	a.callablesSeen[t.Entity] = true
	sig, err := a.resolveCallableSig(t.Entity)
	if err != nil {
		return err
	}
	// Параметр/результат сам может быть типом "Вызываемый" (обратный
	// вызов, принимающий/возвращающий другой обратный вызов) - его C-typedef
	// обязан существовать РАНЬШЕ, чем typedef sig (он ссылается на него по
	// имени в поле "fn") - добавляем в callableOrder ПОСЛЕ того, как все
	// вложенные сигнатуры уже в нём (тот же принцип post-order, что и
	// instantiator.ensureEntity/ensureFunc у пользовательских generic-типов,
	// internal/semantic/generics.go).
	for _, p := range sig.Params {
		if err := a.registerCallable(p); err != nil {
			return err
		}
	}
	if sig.Result != nil {
		if err := a.registerCallable(*sig.Result); err != nil {
			return err
		}
	}
	a.callableOrder = append(a.callableOrder, sig)
	return nil
}

// analyzeFuncRefExpr резолвит "&имя" - ссылку на уже объявленную функцию
// программы как на значение типа "Вызываемый", без вызова, ЛИБО (если
// "имя" - не функция, а уже объявленная переменная/параметр) - адрес её
// значения ("Указатель<T>", docs/SPEC.md, "Указатели") - функции
// проверяются первыми: перекрыть имя функции локальной переменной с тем же
// именем нельзя (как и везде в языке - функции/сущности верхнего уровня
// делят одно пространство имён с локальными переменными только в свою
// пользу, не наоборот). Те же ограничения, что у "запустить"
// (analyzeLaunchExpr) и по тем же причинам - не встроенная функция (нет
// единой Rech-сигнатуры для checkCallArgs/C-обёртки), не внешняя (нет
// гарантии, что произвольный C-символ можно безопасно завернуть в общее
// соглашение о вызове через окружение замыкания). Generic-шаблон (не
// инстанциация) отсеивается сам собой - под голым именем в sc.funcs
// зарегистрированы только конкретные функции (инстанциации ищутся под
// мангл-именем, см. instantiateGenerics), у шаблона такой записи нет
// вообще.
func analyzeFuncRefExpr(sc *ctx, e *ast.FuncRefExpr) (ir.Expr, error) {
	if builtins.IsReservedName(e.Name) {
		return nil, errAtLine(e.Line, CodeCallable, "\"&%s\" не поддерживает встроенные функции - только обычные функции программы", e.Name)
	}
	if _, overloaded := sc.a.funcOverloads[e.Name]; overloaded {
		return nil, errAtLine(e.Line, CodeCallable, "функция %q перегружена - \"&%s\" без известного типа \"Вызываемый(...)\" неоднозначен: укажите тип явно (переменная/параметр/поле/результат типа \"Вызываемый(...)\"), по нему выбирается перегрузка", e.Name, e.Name)
	}
	sig, ok := sc.funcs[e.Name]
	if !ok {
		if varType, isVar := sc.lookup(e.Name); isVar {
			// Само захваченное по ссылке имя, ещё раз через "&" - явно НЕ
			// поддержано (тот же принцип, что и у analyzeIncDecExpr выше):
			// AddressOfExpr взял бы адрес МЕСТНОГО слота-указателя лямбды
			// (env-поле), не адрес исходной внешней переменной - тихо
			// неверная семантика вместо ясной ошибки.
			if _, isByRef := sc.byRefPointerType(e.Name); isByRef {
				return nil, errAtLine(e.Line, CodeCallable, "%q уже захвачено по ссылке (\"&%s\" в списке захвата лямбды) - повторный \"&%s\" не поддержан", e.Name, e.Name, e.Name)
			}
			ptrType, err := pointerTypeFor(sc, varType)
			if err != nil {
				return nil, diagnostics.WithPos(err, diagnostics.Position{File: currentFile, Line: e.Line})
			}
			receiver := &ir.Identifier{Name: e.Name, Type: varType}
			return &ir.AddressOfExpr{Receiver: receiver, Type: ptrType, Line: e.Line}, nil
		}
		return nil, errAtLine(e.Line, CodeNameResolution, "функция %q не объявлена", e.Name)
	}
	if sig.IsExtern {
		return nil, errAtLine(e.Line, CodeCallable, "\"&%s\" не поддерживает внешние функции (\"внешняя функция\")", e.Name)
	}
	return funcRefFromSig(sc, e.Name, sig, e.Line)
}

// funcSigCallableType - тип "Вызываемый(...)" значения "&имя" для функции
// с сигнатурой sig.
func funcSigCallableType(sig funcSig) ir.Type {
	var result *ir.Type
	if sig.HasReturn {
		rt := sig.ReturnType
		result = &rt
	}
	return ir.CallableType(sig.Params, result)
}

// funcRefFromSig строит "&имя" для уже выбранной сигнатуры: funcName - имя,
// под которым функция известна backend'ам (голое имя или MangledName
// перегрузки).
func funcRefFromSig(sc *ctx, funcName string, sig funcSig, line int) (ir.Expr, error) {
	t := funcSigCallableType(sig)
	if err := sc.a.registerCallable(t); err != nil {
		return nil, diagnostics.WithPos(err, diagnostics.Position{File: currentFile, Line: line})
	}
	return &ir.FuncRefExpr{FuncName: funcName, Type: t}, nil
}

// analyzeOverloadedFuncRef - "&имя" перегруженной функции там, где известен
// ожидаемый тип target ("Вызываемый(...)" переменной/параметра/поля/
// результата, coerceExpr): выбирается перегрузка, у которой типы параметров
// и результата совпадают с target в точности (без неявных преобразований -
// значение "Вызываемый" не приводится к другой сигнатуре и при обычном
// присваивании). ok == false - имя не перегружено или target не
// "Вызываемый": вызывающий код идёт обычным путём analyzeExpr.
func analyzeOverloadedFuncRef(sc *ctx, e *ast.FuncRefExpr, target ir.Type) (ir.Expr, bool, error) {
	group, overloaded := sc.a.funcOverloads[e.Name]
	if !overloaded || target.Kind != ir.KindCallable {
		return nil, false, nil
	}
	for _, sig := range group {
		if funcSigCallableType(sig) == target {
			ref, err := funcRefFromSig(sc, sig.MangledName, sig, e.Line)
			return ref, true, err
		}
	}
	return nil, true, errAtLine(e.Line, CodeCallable, "ни одна перегрузка функции %q не подходит под тип %s", e.Name, target)
}

// analyzeLambdaExpr анализирует "функция(<парам>: <Тип>, ...): <ТипРезультата>
// [<список захвата>] { <тело> }" без имени - параметры/тело так же, как у
// обычной функции (analyzeParamsAndBody), но в собственном ctx с
// parent = sc (newLambdaCtx).
//
// БЕЗ явного списка захвата (e.HasCaptures == false, прежнее и по-прежнему
// умолчание) - свободные переменные тела (найденные через ctx.lookup, см.
// package doc ctx.parent) становятся Captures лямбды - копией значения на
// момент создания, тем же правилом, что и обычное присваивание (см.
// package doc ir.CaptureVar).
//
// С явным списком (analyzeCaptureList ниже) - список ЗАМЕНЯЕТ этот
// механизм целиком (см. package doc ast.LambdaExpr.Captures): lc.parent
// сбрасывается в nil ДО анализа тела - lookup внутри тела для имени, не
// объявленного явно (параметр ИЛИ элемент списка захвата), проваливается
// с обычной "переменная %q не объявлена", даже если такое имя существует
// у sc - тело лямбды с "[...]" физически не может увидеть НИЧЕГО, кроме
// перечисленного.
//
// Имя (Name) - уникально на всю программу (a.lambdaCounter), backend
// использует его как есть для C-функции тела лямбды.
func analyzeLambdaExpr(sc *ctx, e *ast.LambdaExpr) (*ir.LambdaExpr, error) {
	params := make([]ir.Type, len(e.Params))
	for i, p := range e.Params {
		t, err := resolveTypeName(sc.entities, sc.methods, sc.aliases, sc.interfaces, sc.enums, p.Type)
		if err != nil {
			return nil, diagnostics.WrapAt(err, diagnostics.Position{File: currentFile, Line: p.Line}, "лямбда: параметр %q", p.Name)
		}
		params[i] = t
	}
	var result ir.Type
	hasReturn := e.ReturnType != ""
	if hasReturn {
		t, err := resolveTypeName(sc.entities, sc.methods, sc.aliases, sc.interfaces, sc.enums, e.ReturnType)
		if err != nil {
			return nil, diagnostics.WrapAt(err, diagnostics.Position{File: currentFile, Line: e.Line}, "лямбда: тип результата")
		}
		result = t
	}

	lc := newLambdaCtx(sc, result, hasReturn)
	irParams := make([]ir.Param, len(e.Params))
	for i, p := range e.Params {
		irParams[i] = ir.Param{Name: p.Name, Type: params[i]}
		if err := lc.declare(p.Name, params[i]); err != nil {
			return nil, diagnostics.WrapAt(err, diagnostics.Position{File: currentFile, Line: p.Line}, "параметр %q", p.Name)
		}
	}

	var explicitCaptures []ir.CaptureVar
	if e.HasCaptures {
		var err error
		explicitCaptures, err = analyzeCaptureList(sc, lc, e.Captures)
		if err != nil {
			return nil, err
		}
		// См. package doc выше - список захвата ЗАМЕНЯЕТ неявный, не
		// дополняет его: lookup внутри тела лямбды не должен подниматься
		// к sc за не перечисленным в списке именем.
		lc.parent = nil
	}

	body, err := analyzeBlock(lc, e.Body)
	if err != nil {
		return nil, err
	}
	flowErr, unreachable, fallsThrough := lc.a.flow(body)
	if flowErr != nil {
		return nil, flowErr
	}
	lc.a.warnUnreachable(unreachable, "лямбда")
	if hasReturn && fallsThrough {
		return nil, errAtLine(e.Line, CodeCallable, "лямбда с объявленным типом результата %s должна заканчиваться \"вернуть <значение>\" на каждом пути выполнения", result)
	}

	var resultPtr *ir.Type
	if hasReturn {
		resultPtr = &result
	}
	t := ir.CallableType(params, resultPtr)
	if err := sc.a.registerCallable(t); err != nil {
		return nil, diagnostics.WithPos(err, diagnostics.Position{File: currentFile, Line: e.Line})
	}

	var captures []ir.CaptureVar
	if e.HasCaptures {
		captures = explicitCaptures
	} else {
		captures = make([]ir.CaptureVar, len(lc.captureOrder))
		for i, name := range lc.captureOrder {
			captures[i] = ir.CaptureVar{Name: name, Type: lc.captures[name]}
		}
	}

	sc.a.lambdaCounter++
	name := fmt.Sprintf("__лямбда_%d", sc.a.lambdaCounter)
	return &ir.LambdaExpr{
		Name: name, Params: irParams, ReturnType: result, HasReturn: hasReturn,
		Captures: captures, Body: body, Type: t,
	}, nil
}

// analyzeCaptureList разрешает явный список захвата "[x, &y, ...]" - каждое
// имя ищется в sc (объемлющая область видимости лямбды, ДО того как
// lc.parent будет сброшен вызывающей стороной), затем объявляется В lc
// (lc.declare) - ОБЫЧНОГО типа T (не Указатель<T>), даже у "&y": весь
// остальной анализ тела лямбды (арифметика, аргументы вызовов, доступ к
// полям и т. д.) видит такое имя как самую обычную переменную типа T,
// ничем не отличающуюся от параметра - "прозрачность" ссылки (см. package
// doc ir.CaptureVar) обеспечивают ТОЛЬКО две точки: analyzeExpr на
// *ast.Identifier (чтение) и *ast.Assign (запись, stmt.go) - обе
// проверяют lc.byRefPointerType(name) ДОПОЛНИТЕЛЬНО к обычному lookup.
// "++"/"--" (analyzeIncDecExpr), "?="
// (analyzeNullCoalesceAssignStmt) и "&y" САМОГО такого имени
// (analyzeFuncRefExpr) для него явно отклонены отдельной проверкой в
// каждом месте - не потому что этого нельзя было бы поддержать, а потому
// что не запрошено (см. их package doc).
func analyzeCaptureList(sc *ctx, lc *ctx, specs []ast.CaptureSpec) ([]ir.CaptureVar, error) {
	captures := make([]ir.CaptureVar, 0, len(specs))
	seen := map[string]bool{}
	for _, cs := range specs {
		if seen[cs.Name] {
			return nil, errAtLine(cs.Line, CodeCallable, "%q дважды в списке захвата лямбды", cs.Name)
		}
		seen[cs.Name] = true
		outerType, ok := sc.lookup(cs.Name)
		if !ok {
			return nil, errAtLine(cs.Line, CodeNameResolution, "%q не объявлено в окружающей области видимости - нечего захватывать", cs.Name)
		}
		if cs.ByRef {
			ptrType, err := pointerTypeFor(sc, outerType)
			if err != nil {
				return nil, diagnostics.WrapAt(err, diagnostics.Position{File: currentFile, Line: cs.Line}, "захват %q по ссылке", cs.Name)
			}
			if err := lc.declare(cs.Name, outerType); err != nil {
				return nil, diagnostics.WithPos(err, diagnostics.Position{File: currentFile, Line: cs.Line})
			}
			if lc.byRefCaptures == nil {
				lc.byRefCaptures = map[string]ir.Type{}
			}
			lc.byRefCaptures[cs.Name] = ptrType
			captures = append(captures, ir.CaptureVar{Name: cs.Name, Type: ptrType, ByRef: true})
			continue
		}
		if err := lc.declare(cs.Name, outerType); err != nil {
			return nil, diagnostics.WithPos(err, diagnostics.Position{File: currentFile, Line: cs.Line})
		}
		captures = append(captures, ir.CaptureVar{Name: cs.Name, Type: outerType})
	}
	return captures, nil
}

// ffiCallableInner - "Вызываемый" внутри "?Вызываемый(...)" (иначе t как
// есть) - сигнатура, которую надо зарегистрировать для указателя на
// функцию, пришедшего от C.
func (a *Analyzer) ffiCallableInner(t ir.Type) ir.Type {
	if t.Kind == ir.KindNullable && a.entities[t.Entity].IsNullable {
		return a.entities[t.Entity].ElemType
	}
	return t
}

// byRefIncDecAssign - "x++"/"x--" инструкцией у захваченной по ссылке
// переменной как "x = x + 1"/"x = x - 1".
func byRefIncDecAssign(e *ast.IncDecExpr) *ast.Assign {
	op := "+"
	if e.Op == "--" {
		op = "-"
	}
	return &ast.Assign{Name: e.Name, Value: &ast.BinaryExpr{
		Op:    op,
		Left:  &ast.Identifier{Name: e.Name, Line: e.Line},
		Right: &ast.IntLiteral{Value: 1, Line: e.Line},
		Line:  e.Line,
	}, Line: e.Line}
}
