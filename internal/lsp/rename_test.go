package lsp

import (
	"sort"
	"strings"
	"testing"
)

// applyRenameEdits - text с заменами edits текущего документа.
func applyRenameEdits(t *testing.T, text string, edits []renameEdit) string {
	t.Helper()
	lines := strings.Split(text, "\n")
	sorted := append([]renameEdit(nil), edits...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].Line != sorted[j].Line {
			return sorted[i].Line > sorted[j].Line
		}
		return sorted[i].Col > sorted[j].Col
	})
	for _, e := range sorted {
		if e.File != "" {
			t.Fatalf("замена в другом файле: %+v", e)
		}
		r := []rune(lines[e.Line-1])
		lines[e.Line-1] = string(r[:e.Col-1]) + e.NewText + string(r[e.Col-1+e.Len:])
	}
	return strings.Join(lines, "\n")
}

func renameAt(t *testing.T, src, lineText, word, newName string) string {
	t.Helper()
	d := newDoc("test://a.rech", src)
	if d.irProg == nil {
		t.Fatalf("документ не разобрался")
	}
	edits, err := d.renameEdits(lineOf(t, src, lineText), runeCol(t, lineText, word), newName)
	if err != nil {
		t.Fatalf("переименование: %v", err)
	}
	out := applyRenameEdits(t, src, edits)
	if after := newDoc("test://a.rech", out); after.irProg == nil {
		t.Fatalf("после переименования программа не разбирается:\n%s", out)
	}
	return out
}

func TestRenameLocalVarDeclinesWordform(t *testing.T) {
	out := renameAt(t, occurrencesTestSrc, `    переменная пароль = "секрет"`, "пароль", "ключ")
	for _, want := range []string{`переменная ключ = "секрет"`, "пользователь авторизовать ключом", "вывести ключ", "Строка пароль", "этот.пароль == пароль"} {
		if !strings.Contains(out, want) {
			t.Errorf("нет %q в\n%s", want, out)
		}
	}
}

const renameTypeSrc = `
сущность Пользователь
{
    имеет:
        Строка имя
}

сущность Заказ
{
    имеет:
        публичный Пользователь покупатель
}

функция создать(): Пользователь
{
    вернуть новый Пользователь()
}

функция главная
{
    переменная з = новый Заказ()
    з.покупатель = создать()
    вывести ` + "`${з.покупатель.имя}\\n`" + `
}
`

func TestRenameTypeReagreesModifiers(t *testing.T) {
	out := renameAt(t, renameTypeSrc, "сущность Пользователь", "Пользователь", "Запись")
	for _, want := range []string{"сущность Запись", "публичная Запись покупатель", "функция создать(): Запись", "вернуть новая Запись()"} {
		if !strings.Contains(out, want) {
			t.Errorf("нет %q в\n%s", want, out)
		}
	}
	if strings.Contains(out, "Пользователь") {
		t.Errorf("осталось старое имя:\n%s", out)
	}
}

func TestRenameFunctionRenamesCalls(t *testing.T) {
	out := renameAt(t, renameTypeSrc, "функция создать(): Пользователь", "создать", "собрать")
	if !strings.Contains(out, "функция собрать()") || !strings.Contains(out, "з.покупатель = собрать()") {
		t.Errorf("вызов не переименован:\n%s", out)
	}
}

func TestRenameRejects(t *testing.T) {
	d := newDoc("test://a.rech", renameTypeSrc)
	cases := []struct{ line, word, newName, want string }{
		{"сущность Пользователь", "Пользователь", "запись", "заглавной"},
		{"функция создать(): Пользователь", "создать", "Собрать", "строчной"},
		{"функция создать(): Пользователь", "создать", "два слова", "не имя"},
		{"функция создать(): Пользователь", "создать", "если", "не имя"},
		{"    з.покупатель = создать()", "покупатель", "клиент", "поля и методы"},
		{"        публичный Пользователь покупатель", "покупатель", "клиент", "поля и методы"},
	}
	for _, c := range cases {
		_, err := d.renameEdits(lineOf(t, renameTypeSrc, c.line), runeCol(t, c.line, c.word), c.newName)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s -> %s: ожидалась ошибка с %q, получено %v", c.word, c.newName, c.want, err)
		}
	}
}

func TestRenameInterfaceDeclinesTypeWordform(t *testing.T) {
	d := newDoc("test://a.rech", multiFileLoggerSrc)
	edits, err := d.renameEdits(lineOf(t, multiFileLoggerSrc, "интерфейс Логгер"), runeCol(t, "интерфейс Логгер", "Логгер"), "Журнал")
	if err != nil {
		t.Fatal(err)
	}
	out := applyRenameEdits(t, multiFileLoggerSrc, edits)
	if !strings.Contains(out, "интерфейс Журнал") || !strings.Contains(out, "реализует Журнал") {
		t.Fatalf("не переименовано:\n%s", out)
	}
	if strings.Contains(out, "КонсольныйЖурнал") {
		t.Fatalf("задето другое имя:\n%s", out)
	}
}

func TestRenameAcrossFilesIncludesImportList(t *testing.T) {
	dir := t.TempDir()
	loggerPath := writeMultiFileSource(t, dir, "логгер.rech", multiFileLoggerSrc)
	writeMultiFileSource(t, dir, "главный.rech", multiFileMainSrc)
	d := newDoc(fileURI(loggerPath), multiFileLoggerSrc)
	line := "сущность КонсольныйЛоггер реализует Логгер"
	edits, err := d.renameEdits(lineOf(t, multiFileLoggerSrc, line), runeCol(t, line, "КонсольныйЛоггер"), "ЭкранныйЛоггер")
	if err != nil {
		t.Fatal(err)
	}
	var other []renameEdit
	for _, e := range edits {
		if e.File != "" {
			other = append(other, e)
		}
	}
	// "использовать Логгер, КонсольныйЛоггер из ..." и "новый КонсольныйЛоггер()".
	if len(other) != 2 {
		t.Fatalf("ожидалось 2 замены в главный.rech, получено %+v", other)
	}
	for _, e := range other {
		if e.NewText != "ЭкранныйЛоггер" {
			t.Fatalf("замена %+v", e)
		}
	}
}

func TestRenameInflectorKeepsCase(t *testing.T) {
	in := newInflector(&doc{}, "Фигура", "Узел")
	for word, want := range map[string]string{"Фигура": "Узел", "Фигуру": "Узел", "Фигурой": "Узлом", "Фигуры": "Узла"} {
		if got, err := in.form(word); err != nil || got != want {
			t.Errorf("%s: получено %q %v, ожидалось %q", word, got, err, want)
		}
	}
	in = newInflector(&doc{}, "пароль", "ключ")
	if got, _ := in.form("паролем"); got != "ключом" {
		t.Errorf("паролем -> %q", got)
	}
}

func TestWarningDiagnosticsShowAgreementAndRawEscape(t *testing.T) {
	src := "структура П\n{\n    имеет:\n        публичное Строка б\n}\n\nфункция главная\n{\n    вывести \"текст\\n\"\n}\n"
	d := newDoc("test://a.rech", src)
	ws := d.warningDiagnostics()
	if len(ws) != 2 || ws[0].Line != 4 || ws[1].Line != 9 {
		t.Fatalf("ожидались предупреждения на строках 4 и 9, получено %+v", ws)
	}
}
