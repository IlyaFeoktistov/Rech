package toolchain

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"time"

	"github.com/IlyaFeoktistov/Rech/internal/version"
)

// Кэш сборки: тот же сгенерированный C, те же аргументы и тот же
// компилятор C - готовый исполняемый файл копируется из кэша без вызова
// компилятора. Каталог - RECH_CACHE ("off" - кэш выключен), иначе
// <пользовательский кэш ОС>/rech/build. Хранятся последние
// buildCacheMaxEntries сборок.

// buildCacheEnv - переменная окружения с каталогом кэша сборки.
const buildCacheEnv = "RECH_CACHE"

// buildCacheMaxEntries - сколько последних сборок хранить.
const buildCacheMaxEntries = 64

// buildCacheBin - имя файла исполняемого файла внутри записи кэша.
const buildCacheBin = "bin"

// buildCacheDir - каталог кэша; "" - кэш выключен.
func buildCacheDir() string {
	if dir := os.Getenv(buildCacheEnv); dir != "" {
		if dir == "off" {
			return ""
		}
		return dir
	}
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "rech", "build")
}

// buildCacheKey - ключ сборки: версия Rech, платформа, компилятор C (путь,
// размер, время изменения), аргументы и содержимое C. Путь самого .c,
// файла заглушек комплекта рядом с ним и выходного файла (временный
// каталог, свой у каждой сборки) заменён меткой и в аргументах, и в
// тексте (#line).
func buildCacheKey(ccPath string, args []string, cPath, out string, src []byte) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s/%s\x00%s\x00", version.Version, runtime.GOOS, runtime.GOARCH, ccPath)
	if info, err := os.Stat(ccPath); err == nil {
		fmt.Fprintf(h, "%d\x00%d\x00", info.Size(), info.ModTime().UnixNano())
	}
	for _, a := range args {
		switch a {
		case cPath:
			a = "<c>"
		case out:
			a = "<out>"
		case bundledStubPath(cPath):
			a = "<stub>"
		}
		fmt.Fprintf(h, "%s\x00", a)
	}
	h.Write(bytes.ReplaceAll(src, []byte(cPath), []byte("<c>")))
	return hex.EncodeToString(h.Sum(nil))
}

// buildCacheGet копирует исполняемый файл записи key в out (с ".exe",
// если запись его несёт); false - записи нет.
func buildCacheGet(dir, key, out string) bool {
	entry := filepath.Join(dir, key)
	for _, ext := range []string{"", ".exe"} {
		src := filepath.Join(entry, buildCacheBin+ext)
		if _, err := os.Stat(src); err != nil {
			continue
		}
		if copyExecutable(src, out+ext) != nil {
			return false
		}
		now := time.Now()
		_ = os.Chtimes(entry, now, now)
		return true
	}
	return false
}

// buildCachePut сохраняет собранный out (или out.exe) под key и
// удаляет самые старые записи сверх buildCacheMaxEntries. Ошибки кэша
// сборку не ломают - запись просто не появится.
func buildCachePut(dir, key, out string) {
	ext := ""
	if _, err := os.Stat(out); err != nil {
		ext = ".exe"
	}
	tmp, err := os.MkdirTemp(dir, "tmp-")
	if err != nil {
		if os.MkdirAll(dir, 0o755) != nil {
			return
		}
		if tmp, err = os.MkdirTemp(dir, "tmp-"); err != nil {
			return
		}
	}
	if copyExecutable(out+ext, filepath.Join(tmp, buildCacheBin+ext)) != nil || os.Rename(tmp, filepath.Join(dir, key)) != nil {
		_ = os.RemoveAll(tmp)
		return
	}
	pruneBuildCache(dir)
}

// pruneBuildCache оставляет buildCacheMaxEntries записей с самым поздним
// временем использования.
func pruneBuildCache(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) <= buildCacheMaxEntries {
		return
	}
	type aged struct {
		name string
		mod  int64
	}
	var all []aged
	for _, e := range entries {
		if info, err := e.Info(); err == nil && e.IsDir() {
			all = append(all, aged{e.Name(), info.ModTime().UnixNano()})
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].mod > all[j].mod })
	for _, a := range all[min(buildCacheMaxEntries, len(all)):] {
		_ = os.RemoveAll(filepath.Join(dir, a.name))
	}
}

// copyExecutable копирует src в dst с правами на исполнение.
func copyExecutable(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
