// Переименование ("textDocument/rename", "textDocument/prepareRename").
//
// Что переименовывается:
//   - локальная переменная/параметр - в текущем документе;
//   - функция, константа, переменная модуля, тип (сущность, структура,
//     интерфейс, перечисление, синоним), объявленные в текущем документе, -
//     в нём и в файлах проекта, которые его используют, включая списки
//     "использовать ... из".
//
// Вхождение в другой словоформе ("паролем", "реализует Фигуру") получает ту
// же форму нового имени; если новое имя так не склоняется, переименование
// отказывает целиком, а не оставляет код наполовину переименованным. При
// переименовании типа модификаторы ("публичный", "статический") и
// "новый" перед ним пересогласуются по роду и числу нового имени - теми же
// правилами, что у быстрого исправления (agreement_fix.go).
//
// Поиск вхождений - по токенам, с той же точностью, что у "references"
// (occurrences.go, references.go): одноимённое, но другое объявление в
// файле-потребителе засчиталось бы тоже. Член сущности ("x.поле",
// "x.метод()") не переименовывается - нужен статический тип каждого
// получателя.
package lsp

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"unicode"

	"github.com/IlyaFeoktistov/Rech/internal/lexer"
	"github.com/IlyaFeoktistov/Rech/internal/morph"
	"github.com/IlyaFeoktistov/Rech/internal/parser"
)

// renameEdit - замена текста токена на позиции (строка/столбец 1-индексные,
// длина в рунах) в файле File ("" - текущий документ).
type renameEdit struct {
	File      string
	Line, Col int
	Len       int
	NewText   string
}

// renameSymbol - то, что переименовывается: лемма (именительный падеж /
// имя как объявлено) и вид.
type renameSymbol struct {
	lemma  string
	local  bool
	isType bool
	tokIdx int
}

var errRenameMember = errors.New("поля и методы сущностей пока не переименовываются - переименуйте объявление и места использования вручную")

// renameSymbolAt - символ под курсором, пригодный для переименования.
func (d *doc) renameSymbolAt(line, col int) (renameSymbol, error) {
	if d.irProg == nil || len(d.tokens) == 0 {
		return renameSymbol{}, errors.New("файл не разобран - исправьте ошибки разбора и повторите")
	}
	i := d.tokenIndexAt(line, col)
	if i < 0 || d.tokens[i].Type != lexer.IDENT {
		return renameSymbol{}, errors.New("под курсором нет имени")
	}
	if i > 0 && (isMemberDot(d.tokens[i-1].Type) || d.tokens[i-1].Type == lexer.DBLCOLON) {
		return renameSymbol{}, errRenameMember
	}
	name := d.tokens[i].Value
	if scope := d.scopeAt(line); scope != nil {
		for lemma := range localsAt(scope, line) {
			if d.wordformMatchesLemma(name, lemma) {
				return renameSymbol{lemma: lemma, local: true, tokIdx: i}, nil
			}
		}
	}
	if lemma, ok := d.typeWordform(name); ok {
		if !d.declaresTypeHere(lemma) {
			return renameSymbol{}, fmt.Errorf("тип %q объявлен в другом файле - переименуйте его там", lemma)
		}
		return renameSymbol{lemma: lemma, isType: true, tokIdx: i}, nil
	}
	if file, ok := d.topLevelDeclFile(name); ok {
		if file != "" && !d.isCurrentFile(file) {
			return renameSymbol{}, fmt.Errorf("%q объявлено в другом файле - переименуйте его там", name)
		}
		return renameSymbol{lemma: name, tokIdx: i}, nil
	}
	for _, ent := range d.entities {
		for _, f := range ent.Fields {
			if f.Name == name {
				return renameSymbol{}, errRenameMember
			}
		}
	}
	return renameSymbol{}, fmt.Errorf("%q - не переменная, функция, константа или тип этой программы", name)
}

// topLevelDeclFile - файл объявления функции/константы/переменной модуля
// name ("" - текущий документ без пути).
func (d *doc) topLevelDeclFile(name string) (string, bool) {
	if f, ok := d.astFuncs[name]; ok {
		return f.File, true
	}
	if c, ok := d.astConsts[name]; ok {
		return c.File, true
	}
	if v, ok := d.astVars[name]; ok {
		return v.File, true
	}
	return "", false
}

// declaresTypeHere - тип name объявлен в самом документе ("сущность Имя",
// "интерфейс Имя", ...), а не импортирован.
func (d *doc) declaresTypeHere(name string) bool {
	for i := 1; i < len(d.tokens); i++ {
		if d.tokens[i].Value == name && typeDeclKeywords[d.tokens[i-1].Type] {
			return true
		}
	}
	return false
}

// checkNewName - новое имя - один идентификатор, не служебное слово, того
// же регистра первой буквы, что и старое (тип - с заглавной, остальное - со
// строчной).
func checkNewName(oldName, newName string) error {
	toks, err := lexer.New(newName).Tokenize()
	if err != nil || len(toks) < 1 || toks[0].Type != lexer.IDENT || toks[0].Value != newName ||
		(len(toks) > 1 && toks[1].Type != lexer.EOF) {
		return fmt.Errorf("%q - не имя: нужно одно слово из букв, цифр и \"_\", не служебное слово", newName)
	}
	oldUpper := unicode.IsUpper([]rune(oldName)[0])
	if unicode.IsUpper([]rune(newName)[0]) != oldUpper {
		if oldUpper {
			return fmt.Errorf("имя типа пишется с заглавной буквы: %q", newName)
		}
		return fmt.Errorf("имя пишется со строчной буквы: %q", newName)
	}
	return nil
}

// renameEdits - все замены для переименования символа под курсором в
// newName, отсортированные по файлу и позиции.
func (d *doc) renameEdits(line, col int, newName string) ([]renameEdit, error) {
	sym, err := d.renameSymbolAt(line, col)
	if err != nil {
		return nil, err
	}
	if err := checkNewName(sym.lemma, newName); err != nil {
		return nil, err
	}
	if newName == sym.lemma {
		return nil, nil
	}
	infl := newInflector(d, sym.lemma, newName)

	var edits []renameEdit
	addFile := func(file string, toks []lexer.Token, hits []lexer.Token) error {
		renamed := make(map[[2]int]string, len(hits))
		for _, t := range hits {
			text, err := infl.form(t.Value)
			if err != nil {
				return err
			}
			renamed[[2]int{t.Line, t.Col}] = text
			edits = append(edits, renameEdit{File: file, Line: t.Line, Col: t.Col, Len: len([]rune(t.Value)), NewText: text})
		}
		if sym.isType {
			edits = append(edits, reagreeAfterRename(file, toks, renamed)...)
		}
		return nil
	}

	if sym.local {
		scope := d.scopeAt(line)
		from, to := d.scopeLineRange(scope)
		if err := addFile("", d.tokens, d.matchingTokens(d.tokens, from, to, infl.matches)); err != nil {
			return nil, err
		}
		return sortRenameEdits(edits), nil
	}
	last := d.tokens[len(d.tokens)-1].Line
	if err := addFile("", d.tokens, d.matchingTokens(d.tokens, 1, last, infl.matches)); err != nil {
		return nil, err
	}
	if d.path != "" {
		for _, file := range listRechFiles(scanRoot(filepath.Dir(d.path)), d.path) {
			if !fileImportsTarget(file, d.path) {
				continue
			}
			raw, ok := d.foreignTokens(file)
			if !ok {
				continue
			}
			toks := expandTemplateTokens(raw)
			if err := addFile(file, toks, d.matchingTokens(toks, 1, len(toks)+1<<30, infl.matches)); err != nil {
				return nil, err
			}
		}
	}
	return sortRenameEdits(edits), nil
}

// matchingTokens - IDENT-токены toks в строках [from, to], для которых
// match верно, кроме членов ("x.имя", "Тип::имя").
func (d *doc) matchingTokens(toks []lexer.Token, from, to int, match func(string) bool) []lexer.Token {
	var out []lexer.Token
	prev := lexer.EOF
	for _, t := range toks {
		if t.Line >= from && t.Line <= to && t.Type == lexer.IDENT &&
			!isMemberDot(prev) && prev != lexer.DBLCOLON && match(t.Value) {
			out = append(out, t)
		}
		prev = t.Type
	}
	return out
}

// reagreeAfterRename - модификаторы и "новый" в toks, которые после замены
// renamed (позиция -> новый текст) перестают быть согласованными.
func reagreeAfterRename(file string, toks []lexer.Token, renamed map[[2]int]string) []renameEdit {
	before := map[[2]int]bool{}
	for _, f := range parser.AgreementFixes(toks) {
		before[[2]int{f.Tok.Line, f.Tok.Col}] = true
	}
	after := make([]lexer.Token, len(toks))
	copy(after, toks)
	for i, t := range after {
		if text, ok := renamed[[2]int{t.Line, t.Col}]; ok {
			after[i].Value = text
		}
	}
	var out []renameEdit
	for _, f := range parser.AgreementFixes(after) {
		if before[[2]int{f.Tok.Line, f.Tok.Col}] {
			continue
		}
		out = append(out, renameEdit{File: file, Line: f.Tok.Line, Col: f.Tok.Col, Len: len([]rune(f.Tok.Value)), NewText: f.Want})
	}
	return out
}

func sortRenameEdits(edits []renameEdit) []renameEdit {
	sort.SliceStable(edits, func(i, j int) bool {
		a, b := edits[i], edits[j]
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.Col < b.Col
	})
	return edits
}

// inflector - словоформы старого имени и соответствующие формы нового.
type inflector struct {
	oldName, newName string
	oldDicts         []*morph.Dictionary
	newDicts         map[morph.Animacy]*morph.Dictionary
}

// newInflector - словари со старым именем: словарь документа, если имя в
// нём есть, иначе собственные (одушевлённое/неодушевлённое - винительный
// падеж у них разный).
func newInflector(d *doc, oldName, newName string) *inflector {
	in := &inflector{oldName: oldName, newName: newName, newDicts: map[morph.Animacy]*morph.Dictionary{}}
	if d.dict != nil {
		if _, ok := d.dict.Lookup(oldName); ok {
			in.oldDicts = []*morph.Dictionary{d.dict}
			return in
		}
	}
	for _, animacy := range []morph.Animacy{morph.Inanimate, morph.Animate} {
		dict := morph.NewDictionary()
		if dict.RegisterNoun(oldName, animacy) == nil {
			in.oldDicts = append(in.oldDicts, dict)
		}
	}
	return in
}

// matches - word - старое имя или его словоформа.
func (in *inflector) matches(word string) bool {
	if word == in.oldName {
		return true
	}
	_, _, ok := in.analyze(word)
	return ok
}

// analyze - разборы word как формы старого имени и одушевлённость леммы.
func (in *inflector) analyze(word string) ([]morph.Tag, morph.Animacy, bool) {
	for _, dict := range in.oldDicts {
		var tags []morph.Tag
		for _, a := range dict.Analyze(word) {
			if a.POS == morph.Noun && a.Lemma == in.oldName {
				tags = append(tags, a.Tag)
			}
		}
		if len(tags) > 0 {
			l, _ := dict.Lookup(in.oldName)
			return tags, l.Noun.Animacy, true
		}
	}
	return nil, 0, false
}

// form - форма нового имени для вхождения word. Несколько разборов
// (синкретизм: "Точки" - родительный ед. и именительный мн.) - берётся
// единственное число, если оно среди них есть.
func (in *inflector) form(word string) (string, error) {
	if word == in.oldName {
		return in.newName, nil
	}
	tags, animacy, ok := in.analyze(word)
	if !ok {
		return in.newName, nil
	}
	dict, ok := in.newDicts[animacy]
	if !ok {
		dict = morph.NewDictionary()
		if err := dict.RegisterNoun(in.newName, animacy); err != nil {
			dict = nil
		}
		in.newDicts[animacy] = dict
	}
	if dict == nil {
		return "", fmt.Errorf("%q встречается в форме %q, а новое имя %q не склоняется - выберите склоняемое имя", in.oldName, word, in.newName)
	}
	l, _ := dict.Lookup(in.newName)
	sort.SliceStable(tags, func(i, j int) bool { return tags[i].Number == morph.Singular && tags[j].Number != morph.Singular })
	for _, tag := range tags {
		if f, ok := l.Forms[tag]; ok {
			return f, nil
		}
	}
	return "", fmt.Errorf("нет формы нового имени %q для %q", in.newName, word)
}

// handlePrepareRename - диапазон имени под курсором и его лемма как
// начальный текст поля ввода; ошибка - причина, почему переименовать нельзя.
func (s *server) handlePrepareRename(msg *Message) {
	var p docPosition
	if err := json.Unmarshal(msg.Params, &p); err != nil {
		_ = s.rpc.Reply(msg.ID, nil, err)
		return
	}
	d := s.getDoc(p.TextDocument.URI)
	if d == nil {
		_ = s.rpc.Reply(msg.ID, nil, nil)
		return
	}
	sym, err := d.renameSymbolAt(p.Position.Line+1, p.Position.Character+1)
	if err != nil {
		_ = s.rpc.Reply(msg.ID, nil, err)
		return
	}
	t := d.tokens[sym.tokIdx]
	_ = s.rpc.Reply(msg.ID, map[string]any{
		"range":       lspRange(t.Line, t.Col, len([]rune(t.Value))),
		"placeholder": sym.lemma,
	}, nil)
}

// handleRename - WorkspaceEdit со всеми заменами (renameEdits).
func (s *server) handleRename(msg *Message) {
	var p struct {
		docPosition
		NewName string `json:"newName"`
	}
	if err := json.Unmarshal(msg.Params, &p); err != nil {
		_ = s.rpc.Reply(msg.ID, nil, err)
		return
	}
	d := s.getDoc(p.TextDocument.URI)
	if d == nil {
		_ = s.rpc.Reply(msg.ID, nil, nil)
		return
	}
	edits, err := d.renameEdits(p.Position.Line+1, p.Position.Character+1, p.NewName)
	if err != nil {
		_ = s.rpc.Reply(msg.ID, nil, err)
		return
	}
	changes := map[string][]any{}
	for _, e := range edits {
		uri := p.TextDocument.URI
		if e.File != "" {
			uri = fileURI(e.File)
		}
		changes[uri] = append(changes[uri], map[string]any{
			"range":   lspRange(e.Line, e.Col, e.Len),
			"newText": e.NewText,
		})
	}
	_ = s.rpc.Reply(msg.ID, map[string]any{"changes": changes}, nil)
}

// lspRange - LSP-диапазон токена (вход 1-индексный, длина в рунах).
func lspRange(line, col, length int) map[string]any {
	return map[string]any{
		"start": map[string]any{"line": line - 1, "character": col - 1},
		"end":   map[string]any{"line": line - 1, "character": col - 1 + length},
	}
}
