package parser

import (
	"slices"
	"strings"

	"github.com/IlyaFeoktistov/Rech/internal/ast"
	"github.com/IlyaFeoktistov/Rech/internal/diagnostics"
	"github.com/IlyaFeoktistov/Rech/internal/lexer"
	"github.com/IlyaFeoktistov/Rech/internal/morph"
)

func (p *Parser) parseCallExpr() (*ast.CallExpr, error) {
	name := p.advance() // IDENT
	args, err := p.parseArgList()
	if err != nil {
		return nil, diagnostics.Wrap(err, "в аргументах вызова %q", name.Value)
	}
	return &ast.CallExpr{Callee: name.Value, Args: args, Line: name.Line}, nil
}

// parseArgList разбирает "(" [ expr { "," expr } ] ")" - список аргументов,
// общий для строгого вызова функции, конструктора и вызова метода. Позиция
// парсера на входе - на "(".
func (p *Parser) parseArgList() ([]ast.Expr, error) {
	p.advance() // "("
	// Перенос строки после "(" и после каждой "," допустим - тот же приём,
	// что и у списка параметров объявления (parseParams)/списка имён
	// "использовать" (parseUseDecl) - длинный список аргументов можно
	// разбить на несколько строк.
	p.skipNewlines()
	var args []ast.Expr
	if p.cur().Type != lexer.RPAREN {
		for {
			arg, err := p.parseMaybeSpread()
			if err != nil {
				return nil, err
			}
			args = append(args, arg)
			if p.cur().Type != lexer.COMMA {
				break
			}
			p.advance() // ","
			atClose, err := p.skipNewlinesAfterListComma(lexer.RPAREN)
			if err != nil {
				return nil, err
			}
			if atClose {
				break // висячая запятая перед ")"
			}
		}
	}
	p.skipNewlines()
	if _, err := p.expect(lexer.RPAREN); err != nil {
		return nil, err
	}
	return args, nil
}

// parseNewExpr разбирает "создать" IDENT "(" [ expr {"," expr} ] ")" -
// конструктор сущности (шаг 4). Только строгий синтаксис, аргументы
// позиционные по порядку полей - падежное согласование имени типа как
// прямого дополнения отложено (docs/GRAMMAR_DRAFT.md).
// parseNewExpr разбирает конструктор: "новый"/"новая"/"новое"/"новые"
// (согласуется по роду/числу с именем сущности - см. checkNewKeywordAgreement)
// type_name "(" args ")". Аргументы - либо позиционные (по порядку полей,
// как раньше), либо именованные (`имя_поля: значение`, в любом порядке) -
// смешивать в одном вызове нельзя.
func (p *Parser) parseNewExpr() (ast.Expr, error) {
	kw, err := p.expect(lexer.KwNew)
	if err != nil {
		return nil, err
	}
	typeName, err := p.parseTypeName()
	if err != nil {
		return nil, diagnostics.Wrap(err, "после %q ожидалось имя сущности", kw.Value)
	}
	p.softAgree(p.checkNewKeywordAgreement(kw, typeName))
	if p.cur().Type != lexer.LPAREN {
		return nil, errAt(p.cur().Line, p.cur().Col, CodeUnexpectedToken, "после имени сущности %q ожидалось \"(\"", typeName)
	}
	p.advance() // "("
	p.skipNewlines()

	var args []ast.Expr
	var fieldNames []string
	if p.cur().Type != lexer.RPAREN {
		labeled := p.cur().Type == lexer.IDENT && p.peekAt(1).Type == lexer.COLON
		for {
			nowLabeled := p.cur().Type == lexer.IDENT && p.peekAt(1).Type == lexer.COLON
			if nowLabeled != labeled {
				return nil, errAt(p.cur().Line, p.cur().Col, CodeUnexpectedToken, "в конструкторе %q нельзя смешивать именованные и позиционные аргументы", typeName)
			}
			if labeled {
				label, err := p.expect(lexer.IDENT)
				if err != nil {
					return nil, err
				}
				p.advance() // ":"
				val, err := p.parseExpr()
				if err != nil {
					return nil, diagnostics.Wrap(err, "в значении поля %q конструктора %q", label.Value, typeName)
				}
				fieldNames = append(fieldNames, label.Value)
				args = append(args, val)
			} else {
				val, err := p.parseExpr()
				if err != nil {
					return nil, diagnostics.Wrap(err, "в аргументах конструктора %q", typeName)
				}
				args = append(args, val)
			}
			if p.cur().Type != lexer.COMMA {
				break
			}
			p.advance() // ","
			atClose, err := p.skipNewlinesAfterListComma(lexer.RPAREN)
			if err != nil {
				return nil, err
			}
			if atClose {
				break // висячая запятая перед ")"
			}
		}
	}
	p.skipNewlines()
	if _, err := p.expect(lexer.RPAREN); err != nil {
		return nil, err
	}
	return &ast.NewExpr{Type: typeName, Args: args, FieldNames: fieldNames, Line: kw.Line}, nil
}

// checkNewKeywordAgreement проверяет, что фактически написанная форма
// конструктора (kw.Value) согласуется по роду/числу с typeName -
// morph.CompoundNounAgreement (составные имена вида "ОпцииКуки" -
// согласование по первому слову) - только если она вообще смогла
// определить род/число (permissive fallback: слово, которое Фаза A и
// словарь OpenCorpora не classify, не блокирует компиляцию - подходит
// любая форма). typeName для generic-инстанциации ("Список<Целое>") -
// согласование по имени шаблона (до "<"), у самого аргумента типа рода нет
// значения здесь.
func (p *Parser) checkNewKeywordAgreement(kw lexer.Token, typeName string) error {
	want, ok := newKeywordFor(typeName)
	if !ok {
		return nil
	}
	if kw.Value != want {
		return errAt(kw.Line, kw.Col, CodeModifierAgree, "модификатор \"новый\" не согласован по роду с сущностью %q", typeName).
			WithHint("требует форму %q, получено %q", want, kw.Value)
	}
	return nil
}

// naturalCallPrepositions - предлоги, разрешённые перед аргументом
// естественного вызова. Чисто декоративные (падеж определяет роль
// аргумента, не предлог, docs/GRAMMAR_DRAFT.md) - парсер их просто пропускает,
// не проверяя согласование с падежом следующего слова. Небольшой курируемый
// список (как и всё в этом движке, а не попытка перечислить все предлоги
// русского языка) - ровно то, что нужно каноническому примеру из
// docs/GRAMMAR_DRAFT.md; расширяется по мере надобности.
var naturalCallPrepositions = map[lexer.TokenType]bool{
	lexer.KwWith: true,
	lexer.KwIn:   true,
	lexer.KwFor:  true,
	lexer.KwFrom: true,
	lexer.KwOf:   true,
}

// startsNaturalCallArg - true, если tok может быть первым токеном аргумента
// естественного вызова (сам аргумент - lexer.IDENT, возможно после предлога
// из naturalCallPrepositions, см. parseNaturalCall) - используется
// parsePrimary (expr.go), чтобы отличить голый идентификатор-значение,
// случайно совпавший именем с какой-то функцией файла, от настоящего начала
// естественного вызова.
func startsNaturalCallArg(tok lexer.Token) bool {
	return tok.Type == lexer.IDENT || naturalCallPrepositions[tok.Type]
}

// parseNaturalCall разбирает естественный вызов - вызов функции без скобок,
// с аргументами, которые связываются с параметрами по падежу словоформы
// (docs/GRAMMAR_DRAFT.md, "Естественный вызов и падежное сопоставление"), а не по
// порядку слов в предложении. Позиция парсера на входе - на имени функции
// (IDENT), params - её параметры в порядке объявления (для построения
// CallExpr.Args по позиции, а не по порядку слов).
//
// Ограничения этой реализации (docs/SPEC.md): аргумент - всегда IDENT,
// ссылающийся на уже объявленную переменную (лемма из p.dict), не литерал;
// вся фраза - в одной строке (без продолжения по отступу).
// parseNaturalCall разбирает естественный вызов - вызов функции без скобок.
// Каждый параметр получает ровно один аргумент-словоформу; связывание -
// в два прохода (docs/SPEC.md, "Вызов функции (естественный синтаксис)"):
//
//  1. Падежное сопоставление - только для параметров с падежной ролью
//     (Param.CaseWord != ""), как и раньше: словоформа должна грамматически
//     подходить по падежу (и по одушевлённости для кого/что) ещё не
//     занятому помеченному параметру.
//  2. Аргументы, не занявшие место на проходе 1 (в порядке, в котором они
//     написаны), заполняют по порядку объявления оставшиеся параметры БЕЗ
//     падежной роли - падеж для них не важен, берётся буквальный текст
//     словоформы как имя переменной (без обращения к словарю/лемме).
//
// Параметр с падежной ролью, не получивший подходящий по падежу аргумент
// на проходе 1, не подбирается "на что осталось" на проходе 2 - это
// осталось бы ошибкой пользователя (неверная словоформа), а не поводом
// угадывать.
func (p *Parser) parseNaturalCall(params []ast.Param) (*ast.CallExpr, error) {
	name := p.advance() // имя функции
	args, err := p.matchNaturalCallArgs(name, params, nil)
	if err != nil {
		return nil, err
	}
	return &ast.CallExpr{Callee: name.Value, Args: args, Line: name.Line}, nil
}

// twoVerbsError - во фразе естественного вызова второе слово - тоже имя
// функции.
func twoVerbsError(verb, other lexer.Token) error {
	return errAt(other.Line, other.Col, CodeNaturalCall, "в естественном вызове два слова - имена функций: %q и %q", verb.Value, other.Value).
		WithHint("во фразе естественного вызова ровно одно слово - функция; второй вызов вынесите в переменную или запишите строгим синтаксисом")
}

// naturalArg - словоформа-аргумент естественного вызова и предлог перед
// ней ("" - без предлога).
type naturalArg struct {
	prep string
	tok  lexer.Token
}

// startsPreVerbNaturalCall - true, если с текущего токена начинается
// естественный вызов с аргументами до имени функции ("клиенту оформить
// заказ", "с показателем сложить число"): подряд, в одной строке, идут
// словоформы (каждая - IDENT, возможно после предлога), и после хотя бы
// одной из них встречается имя функции с параметрами. Не потребляет
// токены. Фразу, которая начинается с имени функции, разбирает
// parseNaturalCall.
func (p *Parser) startsPreVerbNaturalCall() bool {
	line := p.cur().Line
	for off, words := 0, 0; ; off, words = off+1, words+1 {
		tok := p.peekAt(off)
		if naturalCallPrepositions[tok.Type] && tok.Line == line {
			off++
			tok = p.peekAt(off)
		}
		if tok.Type != lexer.IDENT || tok.Line != line {
			return false
		}
		if params, isFunc := p.funcParams[tok.Value]; isFunc {
			return words > 0 && len(params) > 0
		}
	}
}

// parsePreVerbNaturalCall разбирает естественный вызов, часть аргументов
// которого стоит до имени функции (startsPreVerbNaturalCall уже это
// проверила): "клиенту оформить заказ", "заказ клиенту оформить". Роли
// аргументов определяются по падежу, как у parseNaturalCall. Ровно одно
// слово фразы - имя функции; слово, которое одновременно и функция, и
// переменная текущего объявления, - ошибка неоднозначности.
func (p *Parser) parsePreVerbNaturalCall() (*ast.CallExpr, error) {
	var pre []naturalArg
	for {
		var prep string
		if naturalCallPrepositions[p.cur().Type] {
			prep = p.advance().Value
		}
		tok := p.advance()
		if params, isFunc := p.funcParams[tok.Value]; isFunc {
			if gen, ok := p.nounDecl[tok.Value]; ok && gen == p.declGen {
				return nil, errAt(tok.Line, tok.Col, CodeNaturalCall, "слово %q в естественном вызове неоднозначно - это и функция, и переменная", tok.Value).
					WithHint("вызовите функцию строгим синтаксисом: %s(...)", tok.Value)
			}
			if prep != "" {
				return nil, errAt(tok.Line, tok.Col, CodeNaturalCall, "перед именем функции %q не может стоять предлог %q", tok.Value, prep)
			}
			args, err := p.matchNaturalCallArgs(tok, params, pre)
			if err != nil {
				return nil, err
			}
			if next := p.cur(); next.Type == lexer.IDENT && next.Line == tok.Line {
				if _, isFunc := p.funcParams[next.Value]; isFunc {
					return nil, twoVerbsError(tok, next)
				}
			}
			return &ast.CallExpr{Callee: tok.Value, Args: args, Line: tok.Line}, nil
		}
		pre = append(pre, naturalArg{prep: prep, tok: tok})
	}
}

// matchNaturalCallArgs - падежное сопоставление аргументов естественного
// вызова, общее для свободной функции (parseNaturalCall) и метода сущности
// (parseNaturalMethodCall, natural_method_call.go) - subject уже
// потреблённый токен-"глагол" вызова (имя функции или имя метода, у обоих
// вызовов ровно одна словоформа), используется только для текста ошибок.
// Позиция парсера на входе - на первом токене-аргументе (сразу после
// subject). pre - аргументы, уже прочитанные до subject (у фразы с
// аргументами до имени функции): они занимают первые места, остальные
// дочитываются после subject. Среди дочитанных слов не может быть имени
// другой функции, если pre не пуст.
func (p *Parser) matchNaturalCallArgs(subject lexer.Token, params []ast.Param, pre []naturalArg) ([]ast.Expr, error) {
	name := subject
	if len(params) > 0 && params[len(params)-1].Variadic {
		return nil, errAt(name.Line, name.Col, CodeNaturalCall, "%q с вариативным параметром вызывается только строгим синтаксисом: %s(...)", name.Value, name.Value)
	}
	if len(pre) > len(params) {
		extra := pre[len(params)].tok
		return nil, errAt(extra.Line, extra.Col, CodeNaturalCall, "словоформа %q лишняя в вызове %q", extra.Value, name.Value)
	}

	tokens := make([]lexer.Token, len(params))
	// tokenPrep[i] - предлог, реально стоявший перед tokens[i] в исходном
	// тексте ("" - не было). Для большинства падежных имён декоративно и не
	// проверяется, но для параметров с morph.MandatoryPrepositions (ParamWith*/
	// ParamFor*/ParamWhereTo/ParamWhereFrom) обязателен и должен входить в
	// её список допустимых предлогов - см. проверку ниже, после того как
	// токен сопоставлен с параметром (какой параметр - неизвестно, пока не
	// пройден проход 1).
	tokenPrep := make([]string, len(params))
	for i := range tokens {
		if i < len(pre) {
			tokens[i], tokenPrep[i] = pre[i].tok, pre[i].prep
			continue
		}
		if naturalCallPrepositions[p.cur().Type] {
			tokenPrep[i] = p.cur().Value
			p.advance()
		}
		argTok, err := p.expect(lexer.IDENT)
		if err != nil {
			return nil, diagnostics.Wrap(err, "в естественном вызове %q: не хватает аргументов (не заполнено ещё %d)", name.Value, len(params)-i)
		}
		if _, isFunc := p.funcParams[argTok.Value]; isFunc && len(pre) > 0 {
			return nil, twoVerbsError(name, argTok)
		}
		tokens[i] = argTok
	}

	args := make([]ast.Expr, len(params))
	filled := make([]bool, len(params))
	tokenUsed := make([]bool, len(tokens))

	// Проход 1: падежное сопоставление для параметров с падежной ролью.
	for ti, argTok := range tokens {
		analyses := p.dict.Analyze(argTok.Value)
		if len(analyses) == 0 {
			continue // не опознано словарём - может ещё подойти на проходе 2
		}
		matchIdx := -1
		matchLemma := ""
		for i, param := range params {
			if filled[i] || param.CaseWord == "" {
				continue
			}
			paramCase, _ := morph.CaseOfParamName(param.CaseWord)
			for _, a := range analyses {
				if a.POS != morph.Noun || a.Tag.Case != paramCase {
					continue
				}
				if wantAnimacy, ok := morph.AnimacyRequiredByParamName(param.CaseWord); ok {
					lemma, lok := p.dict.Lookup(a.Lemma)
					if !lok || lemma.Noun == nil || lemma.Noun.Animacy != wantAnimacy {
						continue
					}
				}
				if matchIdx != -1 && (matchIdx != i || matchLemma != a.Lemma) {
					return nil, errAt(argTok.Line, argTok.Col, CodeNaturalCall, "словоформа %q неоднозначна - подходит сразу нескольким незаполненным параметрам вызова %q", argTok.Value, name.Value)
				}
				matchIdx, matchLemma = i, a.Lemma
			}
		}
		if matchIdx != -1 {
			if allowed, needsPrep := morph.MandatoryPrepositions(params[matchIdx].CaseWord); needsPrep && !slices.Contains(allowed, tokenPrep[ti]) {
				return nil, errAt(argTok.Line, argTok.Col, CodeNaturalCall, "параметру %q нужен предлог (%s) перед аргументом", params[matchIdx].Name, strings.Join(allowed, "/"))
			}
			args[matchIdx] = &ast.Identifier{Name: matchLemma, Line: argTok.Line}
			filled[matchIdx] = true
			tokenUsed[ti] = true
		}
	}

	// Проход 2: оставшиеся токены по порядку - в оставшиеся параметры без
	// падежной роли, по порядку объявления.
	ti := 0
	for i, param := range params {
		if filled[i] || param.CaseWord != "" {
			continue
		}
		for ti < len(tokenUsed) && tokenUsed[ti] {
			ti++
		}
		if ti >= len(tokens) {
			break // не хватило аргументов - разберётся общая проверка ниже
		}
		args[i] = &ast.Identifier{Name: tokens[ti].Value, Line: tokens[ti].Line}
		filled[i] = true
		tokenUsed[ti] = true
		ti++
	}

	for i, param := range params {
		if !filled[i] {
			if param.CaseWord != "" {
				return nil, errAt(name.Line, name.Col, CodeNaturalCall, "не удалось подобрать по падежу аргумент для параметра %q вызова %q", param.Name, name.Value)
			}
			return nil, errAt(name.Line, name.Col, CodeNaturalCall, "не хватает аргументов для параметра %q вызова %q", param.Name, name.Value)
		}
	}
	for i, used := range tokenUsed {
		if !used {
			return nil, errAt(tokens[i].Line, tokens[i].Col, CodeNaturalCall, "словоформа %q лишняя в вызове %q", tokens[i].Value, name.Value)
		}
	}

	return args, nil
}

// naturalCallPutWord - контекстное слово "положить" в продолжении "...
// и положить в <переменная>" (parseNaturalCallContinuation) - НЕ заведено
// отдельным токеном лексера, в отличие от "и"/"вывести"/"в": "положить"
// уже занято как имя метода Стопка<T> (docs/MANUAL.md,
// "положить(значение: T)"), обычный IDENT после точки
// ("стопка.положить(...)") - зарезервировать его как ключевое слово
// лексера сломало бы этот вызов. Здесь просто сравнивается буквальное
// значение текущего IDENT-токена, в позиции сразу после "и", где имя
// метода появиться не может.
const naturalCallPutWord = "положить"

// parseNaturalCallContinuation разбирает необязательное продолжение
// естественного вызова call - "и <действие>" (docs/GRAMMAR_DRAFT.md,
// "Естественный вызов как значение"):
//
//	<вызов> и вывести               - печатает результат немедленно
//	<вызов> и положить в <имя>      - сохраняет результат в имя (обычное
//	                                   присваивание уже существующей
//	                                   переменной либо, если имя -
//	                                   отложенное объявление того же блока
//	                                   ("переменная имя" без "=",
//	                                   pendingvar.go) - её объявление)
//
// Без "и" - как раньше: результат отбрасывается, самостоятельная
// инструкция. Оба продолжения не требуют новых токенов лексера сверх уже
// существующих (KwAnd/KwPrint/KwIn) - только сам факт "и" сразу после
// фразы естественного вызова снимает неоднозначность (docs/GRAMMAR_DRAFT.md,
// закрытый этим открытый вопрос): граница фразы уже известна (ровно
// len(params) словоформ, см. parseNaturalCall), "и" - явный маркер
// продолжения, не часть выражения.
func (p *Parser) parseNaturalCallContinuation(call *ast.CallExpr) (ast.Stmt, error) {
	stmt, has, err := p.parseNaturalCallContinuationCore(call, call.Line)
	if err != nil {
		return nil, err
	}
	if has {
		return stmt, nil
	}
	return &ast.ExprStmt{Call: call, Line: call.Line}, nil
}

// parseNaturalCallContinuationCore - общая часть parseNaturalCallContinuation
// (вызов свободной функции) и parseNaturalMethodCallContinuation
// (natural_method_call.go, вызов метода) - разбирает необязательное "и
// <действие>" после уже разобранного вызова call (оба вида вызова
// естественного синтаксиса продолжаются одинаково, docs/GRAMMAR_DRAFT.md,
// "Естественный вызов как значение"). hasContinuation == false ("и" не
// найдено) - вызывающая сторона сама строит ExprStmt для СВОЕГО конкретного
// вида вызова (ast.ExprStmt.Call vs .MethodCall - разные поля, не общий
// интерфейс), это единственное, что не обобщено здесь.
func (p *Parser) parseNaturalCallContinuationCore(call ast.Expr, line int) (stmt ast.Stmt, hasContinuation bool, err error) {
	if p.cur().Type != lexer.KwAnd {
		return nil, false, nil
	}
	p.advance() // "и"
	if p.cur().Type == lexer.KwPrint {
		p.advance()
		return &ast.PrintStmt{Value: call, Line: line}, true, nil
	}
	if p.cur().Type == lexer.IDENT && p.cur().Value == naturalCallPutWord {
		p.advance() // "положить"
		if _, err := p.expect(lexer.KwIn); err != nil {
			return nil, true, diagnostics.Wrap(err, "после %q ожидалось \"в\" и имя переменной", naturalCallPutWord)
		}
		target, err := p.expect(lexer.IDENT)
		if err != nil {
			return nil, true, diagnostics.Wrap(err, "после \"в\" ожидалось имя переменной")
		}
		return &ast.Assign{Name: target.Value, Value: call, Line: target.Line}, true, nil
	}
	return nil, true, errAt(p.cur().Line, p.cur().Col, CodeUnexpectedToken, "после \"и\" ожидалось \"вывести\" или %q в <переменная>, получено %q", naturalCallPutWord, p.cur().Value)
}

// parseMaybeSpread - выражение аргумента/элемента литерала списка, с
// необязательным "..." впереди (ast.SpreadExpr).
func (p *Parser) parseMaybeSpread() (ast.Expr, error) {
	if p.cur().Type != lexer.ELLIPSIS {
		return p.parseExpr()
	}
	tok := p.advance() // "..."
	value, err := p.parseExpr()
	if err != nil {
		return nil, diagnostics.Wrap(err, "после \"...\"")
	}
	return &ast.SpreadExpr{Value: value, Line: tok.Line}, nil
}
