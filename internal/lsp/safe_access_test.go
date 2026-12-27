package lsp

import (
	"strings"
	"testing"
)

const safeAccessSrc = `структура Точка
{
    имеет:
        Целое x
        Целое y
}

функция главная
{
    Список<Точка> точки = [новая Точка(1, 2)]
    ?Точка т = точки[0]
    Целое а = т?.x ?? 0
    Целое б = точки[0]?.y ?? 0
}
`

func completionLabels(items []CompletionItem) map[string]bool {
	out := map[string]bool{}
	for _, it := range items {
		out[it.Label] = true
	}
	return out
}

// TestCompletionAfterSafeAccess - после "?." те же поля, что после ".",
// в том числе у элемента "точки[0]?.".
func TestCompletionAfterSafeAccess(t *testing.T) {
	d := newDoc("test://a.rech", safeAccessSrc)
	if d.irProg == nil {
		t.Fatalf("документ не разобрался")
	}
	for _, c := range []struct{ needle, lineText string }{
		{"Целое а = т?.x", "    Целое а = т?.x ?? 0"},
		{"Целое б = точки[0]?.y", "    Целое б = точки[0]?.y ?? 0"},
	} {
		line := lineOf(t, safeAccessSrc, c.needle)
		col := runeCol(t, c.lineText, "?.") + 2
		labels := completionLabels(d.completion(line, col))
		if !labels["x"] || !labels["y"] {
			t.Fatalf("%s: ожидались поля x и y, получено %v", c.needle, labels)
		}
	}
}

// TestCompletionAfterSafeAccessIncompleteLine - строка ещё не дописана.
func TestCompletionAfterSafeAccessIncompleteLine(t *testing.T) {
	src := strings.Replace(safeAccessSrc, "    Целое б = точки[0]?.y ?? 0", "    точки[0]?.", 1)
	d := newDoc("test://a.rech", src)
	line := lineOf(t, src, "    точки[0]?.")
	labels := completionLabels(d.completion(line, len([]rune("    точки[0]?."))+1))
	if !labels["x"] || !labels["y"] {
		t.Fatalf("ожидались поля x и y, получено %v", labels)
	}
}

func TestHoverOnSafeAccessField(t *testing.T) {
	d := newDoc("test://a.rech", safeAccessSrc)
	line := lineOf(t, safeAccessSrc, "Целое а = т?.x")
	text, ok := d.hover(line, runeCol(t, "    Целое а = т?.x ?? 0", "x"))
	if !ok || !strings.Contains(text, "Точка.x") {
		t.Fatalf("ожидался hover поля Точка.x, получено %q, %v", text, ok)
	}
}
