package toolchain

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/IlyaFeoktistov/Rech/internal/compiler"
)

func makeBundledDeps(t *testing.T, archives ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, sub := range []string{"include", "lib"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, a := range archives {
		if err := os.WriteFile(filepath.Join(dir, "lib", a), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestBundledDepsFlagsDefinesStaticNghttp2OnlyWhenBundled(t *testing.T) {
	inc, _ := bundledDepsFlagsIn(makeBundledDeps(t, "libnghttp2.a"))
	if !slices.Contains(inc, "-DNGHTTP2_STATICLIB") {
		t.Errorf("libnghttp2.a в комплекте, нет -DNGHTTP2_STATICLIB: %v", inc)
	}
	inc, _ = bundledDepsFlagsIn(makeBundledDeps(t, "libgc.a"))
	if slices.Contains(inc, "-DNGHTTP2_STATICLIB") {
		t.Errorf("libnghttp2.a нет в комплекте, а -DNGHTTP2_STATICLIB есть: %v", inc)
	}
	if inc, lib := bundledDepsFlagsIn(""); inc != nil || lib != nil {
		t.Errorf("без deps флагов быть не должно: %v %v", inc, lib)
	}
}

func TestWithBundledLinkDepsInsertsDepsAfterBundledLibrary(t *testing.T) {
	link := []string{"-lm", "-lgc", "-lpq", "-lpng", "-ljpeg"}
	dir := makeBundledDeps(t, "libpng.a", "libpq.a")
	got := strings.Join(withBundledLinkDeps(dir, link), " ")
	if !strings.Contains(got, "-lpng -lz -ljpeg") {
		t.Errorf("-lz должен идти сразу после -lpng: %s", got)
	}
	if !strings.Contains(got, "-lpq -lpgcommon_shlib -lpgcommon -lpgport_shlib -lssl -lcrypto -lsecur32") {
		t.Errorf("зависимости libpq должны идти сразу после -lpq: %s", got)
	}

	// Библиотеки нет в комплекте - флаги как в AutoLinkLibs.
	if got := withBundledLinkDeps(makeBundledDeps(t), link); !slices.Equal(got, link) {
		t.Errorf("без архивов в deps флаги не меняются: %v", got)
	}
	if got := withBundledLinkDeps("", link); !slices.Equal(got, link) {
		t.Errorf("без deps флаги не меняются: %v", got)
	}
}

func TestBundledStubSourceOnlyForBundledLibpq(t *testing.T) {
	link := []string{"-lm", "-lpq"}
	src := bundledStubSource(makeBundledDeps(t, "libpq.a"), link)
	for _, fn := range []string{"libintl_gettext", "libintl_dgettext", "libintl_dngettext", "libintl_bindtextdomain", "libintl_textdomain"} {
		if !strings.Contains(src, fn+"(") {
			t.Errorf("в заглушках нет %s:\n%s", fn, src)
		}
	}
	if got := bundledStubSource(makeBundledDeps(t, "libpq.a"), []string{"-lm"}); got != "" {
		t.Errorf("программе без -lpq заглушки не нужны: %q", got)
	}
	if got := bundledStubSource(makeBundledDeps(t), link); got != "" {
		t.Errorf("libpq не из комплекта - заглушки не нужны: %q", got)
	}
}

func TestCCArgsStaticRuntimeOnlyForWindowsGCC(t *testing.T) {
	gcc := ccInfo{family: "gcc", major: 14}
	if got := ccArgs(compiler.CBuild{}, "a.c", "a.exe", []string{"-lm"}, "windows", gcc); got[len(got)-1] != windowsStaticRuntimeFlag {
		t.Errorf("Windows gcc: последним должен идти %s: %v", windowsStaticRuntimeFlag, got)
	}
	own := compiler.CBuild{LinkFlagsSet: true, LinkFlags: []string{"-lfoo"}}
	if got := ccArgs(own, "a.c", "a.exe", nil, "windows", gcc); !slices.Contains(got, windowsStaticRuntimeFlag) || slices.Index(got, "-lfoo") > slices.Index(got, windowsStaticRuntimeFlag) {
		t.Errorf("флаги_линковки проекта идут до %s: %v", windowsStaticRuntimeFlag, got)
	}
	for _, c := range []struct {
		goos string
		info ccInfo
	}{{"linux", gcc}, {"darwin", ccInfo{family: "clang"}}, {"windows", ccInfo{family: "clang"}}} {
		if got := ccArgs(compiler.CBuild{}, "a.c", "a", []string{"-lm"}, c.goos, c.info); slices.Contains(got, windowsStaticRuntimeFlag) {
			t.Errorf("%s/%s: %s не нужен: %v", c.goos, c.info.family, windowsStaticRuntimeFlag, got)
		}
	}
}
