package semantic

import (
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strings"

	"github.com/IlyaFeoktistov/Rech/internal/ast"
	"github.com/IlyaFeoktistov/Rech/internal/ir"
)

// Верхняя граница состояний объекта - набор состояний, кроме которых у
// объекта в этой точке программы ТОЧНО ничего не установлено. Хранится в
// established переменной отдельным ключом (stateBoundPrefix + состояния
// через запятую), поэтому слияние веток (intersectEstablished) сохраняет
// границу, только если она одинакова на обоих путях. Если требуемого
// параметром состояния нет в границе, передача аргумента - ошибка
// компиляции, а не проверка во время выполнения (checkCallArgs).
//
// Граница появляется у переменной, получившей "новый Тип(...)", и
// обновляется "становится" и вызовом метода с известным эффектом
// (methodStateEffect). Переменная, значение которой может уйти в другое
// место (stateEscapingNames), границы не получает; передача в функцию
// сбрасывает её вместе с остальным established.
const stateBoundPrefix = "\x00граница:"

// stateBoundKey - ключ границы states.
func stateBoundKey(states map[string]bool) string {
	names := make([]string, 0, len(states))
	for s := range states {
		names = append(names, s)
	}
	sort.Strings(names)
	return stateBoundPrefix + strings.Join(names, ",")
}

// stateBoundOf - граница из набора established; ok == false - её нет.
func stateBoundOf(set map[string]bool) (map[string]bool, bool) {
	for k := range set {
		if rest, ok := strings.CutPrefix(k, stateBoundPrefix); ok {
			out := map[string]bool{}
			if rest != "" {
				for _, s := range strings.Split(rest, ",") {
					out[s] = true
				}
			}
			return out, true
		}
	}
	return nil, false
}

// withStateBound - копия set с границей bound (nil - без границы).
func withStateBound(set, bound map[string]bool) map[string]bool {
	out := make(map[string]bool, len(set)+1)
	for k := range set {
		if !strings.HasPrefix(k, stateBoundPrefix) {
			out[k] = true
		}
	}
	if bound != nil {
		out[stateBoundKey(bound)] = true
	}
	return out
}

// dropStateBounds снимает границу у переменных names во всех слоях
// layers (копируя затронутые наборы - они бывают общими у нескольких
// переменных и снимков).
func dropStateBounds(layers []map[string]map[string]bool, names map[string]bool) {
	for _, layer := range layers {
		for name, set := range layer {
			if !names[name] {
				continue
			}
			if _, ok := stateBoundOf(set); ok {
				layer[name] = withStateBound(set, nil)
			}
		}
	}
}

// newObjectStateBound - граница состояний объекта сразу после "новый
// entity(...)": состояния, которые могут установить конструкторы цепочки
// наследования. ok == false - конструктор передаёт "этот" дальше или
// вызывает его методы, и граница неизвестна.
func newObjectStateBound(sc *ctx, entity string) (map[string]bool, bool) {
	sig, ok := sc.entities[entity]
	if !ok || !sig.HasStateFlags {
		return nil, false
	}
	bound := map[string]bool{}
	for name := entity; name != ""; name = sc.entities[name].BaseName {
		info, ok := sc.a.ctorStateEffects[name]
		if !ok {
			continue
		}
		if !info.known {
			return nil, false
		}
		for s := range info.becomes {
			bound[s] = true
		}
	}
	return bound, true
}

// stateEffect - какие состояния может установить тело метода или
// конструктора на "этот". known == false - тело передаёт "этот" дальше,
// вызывает его методы или переводит в состояние, не объявленное самой
// сущностью: эффект неизвестен.
type stateEffect struct {
	becomes map[string]bool
	known   bool
}

// bodyStateEffect вычисляет stateEffect тела body; states - собственные
// состояния сущности (полная форма -> краткая).
func bodyStateEffect(body []ast.Stmt, states map[string]string) stateEffect {
	eff := stateEffect{becomes: map[string]bool{}, known: true}
	walkAST(reflect.ValueOf(body), func(parent reflect.Type, field string, node any) bool {
		switch n := node.(type) {
		case *ast.BecomeStmt:
			if _, onThis := n.Receiver.(*ast.ThisExpr); onThis {
				if base, ok := states[n.State]; ok {
					eff.becomes[base] = true
				} else {
					eff.known = false
				}
			}
		case *ast.ThisExpr:
			if !thisPositionKeepsStates(parent, field) {
				eff.known = false
			}
		case *ast.LambdaExpr, *ast.LaunchExpr, *ast.CoroLaunchExpr:
			if containsThis(node) {
				eff.known = false
			}
			return false
		}
		return true
	})
	return eff
}

// thisPositionKeepsStates - "этот" на этом месте не может изменить
// состояния объекта: получатель "становится" (его учитывает
// bodyStateEffect), чтение или запись поля.
func thisPositionKeepsStates(parent reflect.Type, field string) bool {
	if field != "Receiver" {
		return false
	}
	switch parent {
	case reflect.TypeFor[ast.BecomeStmt](), reflect.TypeFor[ast.FieldAccess](), reflect.TypeFor[ast.FieldAssign]():
		return true
	}
	return false
}

// containsThis - в поддереве node встречается "этот".
func containsThis(node any) bool {
	found := false
	walkAST(reflect.ValueOf(node), func(_ reflect.Type, _ string, n any) bool {
		if _, ok := n.(*ast.ThisExpr); ok {
			found = true
		}
		return !found
	})
	return found
}

// stateEscapingNames - имена переменных body, значение которых может
// оказаться ещё где-то: имя встречается не только получателем метода,
// поля, "становится", операндом "относится к" и не только прямым
// аргументом вызова (вызов сам сбрасывает established аргумента). Присваивание другой переменной,
// элементу, полю, возврат, лямбда, "запустить" - уход значения. У таких
// переменных граница состояний не заводится: объект мог бы сменить
// состояние через другое имя.
func stateEscapingNames(body []ast.Stmt) map[string]bool {
	out := map[string]bool{}
	walkAST(reflect.ValueOf(body), func(parent reflect.Type, field string, node any) bool {
		switch n := node.(type) {
		case *ast.Identifier:
			if !identPositionKeepsValue(parent, field) {
				out[n.Name] = true
			}
		case *ast.LambdaExpr, *ast.LaunchExpr, *ast.CoroLaunchExpr:
			for name := range mentionedNames(node) {
				out[name] = true
			}
			return false
		}
		return true
	})
	return out
}

// identPositionKeepsValue - переменная на этом месте не отдаёт своё
// значение никуда, кроме вызова (см. stateEscapingNames).
func identPositionKeepsValue(parent reflect.Type, field string) bool {
	switch parent {
	case reflect.TypeFor[ast.MethodCallExpr]():
		return field == "Receiver" || field == "Args"
	case reflect.TypeFor[ast.CallExpr]():
		return field == "Args"
	case reflect.TypeFor[ast.FieldAccess](), reflect.TypeFor[ast.FieldAssign](), reflect.TypeFor[ast.BecomeStmt]():
		return field == "Receiver"
	case reflect.TypeFor[ast.IsExpr]():
		return field == "Value"
	}
	return false
}

// mentionedNames - все имена переменных, упомянутые в поддереве node:
// идентификаторы и имена слева от "=" и в объявлениях.
func mentionedNames(node any) map[string]bool {
	out := map[string]bool{}
	walkAST(reflect.ValueOf(node), func(_ reflect.Type, _ string, n any) bool {
		v := reflect.ValueOf(n)
		if v.Kind() == reflect.Pointer && v.Elem().Kind() == reflect.Struct {
			if f := v.Elem().FieldByName("Name"); f.IsValid() && f.Kind() == reflect.String {
				out[f.String()] = true
			}
		}
		return true
	})
	return out
}

// walkAST обходит дерево AST, начиная с v, и вызывает visit для каждого
// узла-указателя на структуру; parent/field - структура и поле, в котором
// лежит узел (у элемента среза - поле самого среза). visit == false - не
// заходить внутрь узла.
func walkAST(v reflect.Value, visit func(parent reflect.Type, field string, node any) bool) {
	walkValue(v, nil, "", visit)
}

func walkValue(v reflect.Value, parent reflect.Type, field string, visit func(reflect.Type, string, any) bool) {
	switch v.Kind() {
	case reflect.Interface:
		if !v.IsNil() {
			walkValue(v.Elem(), parent, field, visit)
		}
	case reflect.Pointer:
		if v.IsNil() || v.Elem().Kind() != reflect.Struct {
			return
		}
		if !visit(parent, field, v.Interface()) {
			return
		}
		walkStruct(v.Elem(), visit)
	case reflect.Struct:
		walkStruct(v, visit)
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			walkValue(v.Index(i), parent, field, visit)
		}
	}
}

func walkStruct(v reflect.Value, visit func(reflect.Type, string, any) bool) {
	t := v.Type()
	for i := range t.NumField() {
		if !t.Field(i).IsExported() {
			continue
		}
		walkValue(v.Field(i), t, t.Field(i).Name, visit)
	}
}

// methodStateEffect - эффект вызова метода method у получателя
// статического типа entity на границу состояний: ok == false - эффект
// неизвестен (абстрактный метод, у сущности есть наследники, которые могли
// его переопределить, тело меняет состояния непрозрачно).
func methodStateEffect(sc *ctx, entity string, sig funcSig) (stateEffect, bool) {
	if sig.IsAbstract || !sig.StateEffect.known {
		return stateEffect{}, false
	}
	for name, e := range sc.entities {
		if name != entity && entityHasAncestor(sc, e, entity) {
			return stateEffect{}, false
		}
	}
	return sig.StateEffect, true
}

// entityHasAncestor - entity (или кто-то выше по цепочке) наследует
// ancestor.
func entityHasAncestor(sc *ctx, e entitySig, ancestor string) bool {
	for base := e.BaseName; base != ""; base = sc.entities[base].BaseName {
		if base == ancestor {
			return true
		}
	}
	return false
}

// applyMethodStateBound обновляет границу состояний получателя-переменной
// name после вызова метода с сигнатурой sig.
func applyMethodStateBound(sc *ctx, name string, typ ir.Type, sig funcSig) {
	set := sc.getEstablished(name)
	bound, ok := stateBoundOf(set)
	if !ok {
		return
	}
	eff, known := methodStateEffect(sc, typ.Entity, sig)
	if typ.Kind != ir.KindEntity || !known {
		sc.setEstablished(name, withStateBound(set, nil))
		return
	}
	next := map[string]bool{}
	for s := range bound {
		if !sig.RevokesStates[s] {
			next[s] = true
		}
	}
	for s := range eff.becomes {
		next[s] = true
	}
	sc.setEstablished(name, withStateBound(set, next))
}

// errStateNotReachable - аргумент arg точно не в состоянии required:
// граница его состояний bound. Подсказка называет метод, если ровно один
// метод сущности переводит в required.
func errStateNotReachable(sc *ctx, arg ast.Expr, entity, required string, bound map[string]bool, line int) error {
	subject := "объект"
	var receiver string
	switch a := arg.(type) {
	case *ast.Identifier:
		subject = fmt.Sprintf("объект %q", a.Name)
		receiver = a.Name
	case *ast.NewExpr:
		subject = fmt.Sprintf("только что созданный объект типа %q", entity)
	}
	var msg string
	if len(bound) == 0 {
		msg = fmt.Sprintf("%s ещё не переведён ни в одно состояние, а требуется %q", subject, required)
	} else {
		names := make([]string, 0, len(bound))
		for s := range bound {
			names = append(names, fmt.Sprintf("%q", s))
		}
		sort.Strings(names)
		word := "состоянии"
		if len(names) > 1 {
			word = "состояниях"
		}
		msg = fmt.Sprintf("%s в %s %s, а требуется %q", subject, word, strings.Join(names, ", "), required)
	}
	d := errAtLine(line, CodeStateVerb, "%s", msg)
	if m := soleStateSetter(sc, entity, required); m != "" {
		if receiver != "" {
			d.WithHint("в состояние %q переводит метод %q - вызовите его раньше: %s.%s()", required, m, receiver, m)
		} else {
			d.WithHint("в состояние %q переводит метод %q - вызовите его раньше", required, m)
		}
	}
	return d
}

// soleStateSetter - имя единственного метода сущности entity, тело
// которого переводит "этот" в состояние state; "" - таких методов нет или
// их несколько.
func soleStateSetter(sc *ctx, entity, state string) string {
	var found []string
	for name, sig := range sc.methods[entity] {
		if sig.StateEffect.becomes[state] && !slices.Contains(found, name) {
			found = append(found, name)
		}
	}
	if len(found) != 1 {
		return ""
	}
	return found[0]
}

// stateBoundOfArg - граница состояний аргумента: у переменной - из
// established, у "новый Тип(...)" - по конструкторам.
func stateBoundOfArg(sc *ctx, arg ir.Expr) (map[string]bool, bool) {
	if n, ok := arg.(*ir.NewExpr); ok {
		return newObjectStateBound(sc, n.Entity)
	}
	return stateBoundOf(establishedStatesOf(sc, arg))
}
