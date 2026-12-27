package toolchain

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// bundledDepsDir - каталог "deps" рядом с исполняемым файлом rech
// (установщик Windows кладёт туда include/ и lib/ статических MinGW-сборок
// библиотек, см. installer/windows/fetch_deps.sh). Ищется относительно
// самого rech, не текущего каталога и не зашитого пути - установка может
// быть где угодно. "" - каталога нет.
func bundledDepsDir() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	dir := filepath.Join(filepath.Dir(exe), "deps")
	if st, err := os.Stat(filepath.Join(dir, "include")); err != nil || !st.IsDir() {
		return ""
	}
	return dir
}

// bundledCDefines - макросы для статической сборки библиотеки комплекта:
// определяются, если её архив лежит в deps/lib. Без NGHTTP2_STATICLIB
// заголовок nghttp2 под Windows объявляет функции __declspec(dllimport) и
// программа ссылается на __imp_-символы DLL.
var bundledCDefines = []struct{ archive, define string }{
	{"libnghttp2.a", "-DNGHTTP2_STATICLIB"},
}

// bundledLinkDeps - зависимости статического архива комплекта, которые
// линкуются сразу после его флага из AutoLinkLibs, и C-исходник заглушек
// (stub), который компилируется вместе с программой. Нужны, только если
// архив лежит в deps/lib: системная библиотека (DLL с import-библиотекой)
// тянет свои зависимости сама.
var bundledLinkDeps = []struct {
	flag, archive string
	deps          []string
	stub          string
}{
	{flag: "-lpng", archive: "libpng.a", deps: []string{"-lz"}},
	{flag: "-lpq", archive: "libpq.a", deps: []string{
		"-lpgcommon_shlib", "-lpgcommon", "-lpgport_shlib",
		"-lssl", "-lcrypto",
		"-lsecur32", "-lwldap32", "-lws2_32", "-lcrypt32", "-lbcrypt",
	}, stub: libintlStub},
}

// libintlStub - функции libintl, на которые ссылается статический libpq
// (перевод сообщений, gettext): возвращают исходный текст сообщения.
// Заменяют настоящий libintl (LGPL) - в программу он не линкуется, а
// сообщения libpq остаются английскими.
const libintlStub = `char *libintl_gettext(const char *msgid) { return (char *)msgid; }
char *libintl_dgettext(const char *domain, const char *msgid) { (void)domain; return (char *)msgid; }
char *libintl_ngettext(const char *msgid1, const char *msgid2, unsigned long n) { return (char *)(n == 1 ? msgid1 : msgid2); }
char *libintl_dngettext(const char *domain, const char *msgid1, const char *msgid2, unsigned long n) { (void)domain; return (char *)(n == 1 ? msgid1 : msgid2); }
char *libintl_textdomain(const char *domain) { return (char *)(domain ? domain : "messages"); }
char *libintl_bindtextdomain(const char *domain, const char *dirname) { (void)domain; return (char *)dirname; }
char *libintl_bind_textdomain_codeset(const char *domain, const char *codeset) { (void)domain; return (char *)codeset; }
`

// bundledDepsFlags - флаги компиляции ("-I<deps>/include" и макросы
// bundledCDefines) и "-L<deps>/lib" для линковки, если каталог deps есть.
func bundledDepsFlags() (include, lib []string) {
	return bundledDepsFlagsIn(bundledDepsDir())
}

func bundledDepsFlagsIn(dir string) (include, lib []string) {
	if dir == "" {
		return nil, nil
	}
	include = []string{"-I" + filepath.Join(dir, "include")}
	for _, d := range bundledCDefines {
		if hasBundledArchive(dir, d.archive) {
			include = append(include, d.define)
		}
	}
	return include, []string{"-L" + filepath.Join(dir, "lib")}
}

// withBundledLinkDeps - флаги линковки link, где после флага каждой
// библиотеки комплекта из bundledLinkDeps вставлены её зависимости. dir
// "" - link без изменений.
func withBundledLinkDeps(dir string, link []string) []string {
	if dir == "" {
		return link
	}
	out := make([]string, 0, len(link))
	for _, f := range link {
		out = append(out, f)
		for _, d := range bundledLinkDeps {
			if f == d.flag && hasBundledArchive(dir, d.archive) {
				out = append(out, d.deps...)
			}
		}
	}
	return out
}

// bundledStubSource - заглушки (bundledLinkDeps.stub) библиотек комплекта
// из флагов линковки link одним C-исходником; "" - заглушки не нужны.
func bundledStubSource(dir string, link []string) string {
	if dir == "" {
		return ""
	}
	var src strings.Builder
	for _, d := range bundledLinkDeps {
		if d.stub != "" && slices.Contains(link, d.flag) && hasBundledArchive(dir, d.archive) {
			src.WriteString(d.stub)
		}
	}
	return src.String()
}

// bundledStubPath - файл заглушек рядом со сгенерированным C cPath.
func bundledStubPath(cPath string) string {
	return strings.TrimSuffix(cPath, ".c") + ".deps_stub.c"
}

func hasBundledArchive(dir, archive string) bool {
	st, err := os.Stat(filepath.Join(dir, "lib", archive))
	return err == nil && !st.IsDir()
}
