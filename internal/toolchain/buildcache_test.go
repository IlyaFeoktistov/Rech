package toolchain

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/IlyaFeoktistov/Rech/internal/compiler"
)

// countingCC - компилятор C, который пишет выходной файл и считает вызовы
// (кроме "--version") в count.
func countingCC(t *testing.T) (path, count string) {
	t.Helper()
	dir := t.TempDir()
	path, count = filepath.Join(dir, "cc"), filepath.Join(dir, "count")
	script := `#!/bin/sh
[ "$1" = "--version" ] && { echo "gcc (fake) 14.2.0"; exit 0; }
echo x >> "` + count + `"
while [ $# -gt 0 ]; do [ "$1" = "-o" ] && { echo bin > "$2"; }; shift; done
`
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path, count
}

func calls(t *testing.T, count string) int {
	data, _ := os.ReadFile(count)
	return strings.Count(string(data), "x")
}

// compileIn - CompileC исходника src, записанного во временный каталог
// (свой у каждой сборки, как у compiler.compileProgram), с #line на него.
func compileIn(t *testing.T, cc, src string) string {
	t.Helper()
	dir := t.TempDir()
	cPath, out := filepath.Join(dir, "out.c"), filepath.Join(dir, "out")
	text := strings.ReplaceAll(src, "ПУТЬ", cPath)
	if err := os.WriteFile(cPath, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := (&CC{}).CompileC(cPath, out, compiler.CBuild{CCompiler: cc}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(out); err != nil {
		t.Fatalf("нет выходного файла: %v", err)
	}
	return out
}

func TestBuildCacheReusesBinary(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("поддельный компилятор - shell-скрипт")
	}
	t.Setenv(buildCacheEnv, t.TempDir())
	cc, count := countingCC(t)
	src := "#line 1 \"ПУТЬ\"\nint main(void) { return 0; }\n"
	compileIn(t, cc, src)
	compileIn(t, cc, src) // другой временный каталог - тот же ключ
	if n := calls(t, count); n != 1 {
		t.Fatalf("компилятор вызван %d раз, ожидался 1", n)
	}
	compileIn(t, cc, src+"// другой текст\n")
	if n := calls(t, count); n != 2 {
		t.Fatalf("после изменения текста компилятор вызван %d раз, ожидалось 2", n)
	}
}

func TestBuildCacheOff(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("поддельный компилятор - shell-скрипт")
	}
	t.Setenv(buildCacheEnv, "off")
	cc, count := countingCC(t)
	src := "int main(void) { return 0; }\n"
	compileIn(t, cc, src)
	compileIn(t, cc, src)
	if n := calls(t, count); n != 2 {
		t.Fatalf("при RECH_CACHE=off компилятор вызван %d раз, ожидалось 2", n)
	}
}

func TestBuildCachePrunesOldEntries(t *testing.T) {
	dir := t.TempDir()
	for i := range buildCacheMaxEntries + 5 {
		if err := os.MkdirAll(filepath.Join(dir, strings.Repeat("a", i+1)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	pruneBuildCache(dir)
	entries, _ := os.ReadDir(dir)
	if len(entries) != buildCacheMaxEntries {
		t.Fatalf("осталось %d записей, ожидалось %d", len(entries), buildCacheMaxEntries)
	}
}
