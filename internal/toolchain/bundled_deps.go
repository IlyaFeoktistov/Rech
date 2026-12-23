package toolchain

import (
	"os"
	"path/filepath"
)

// bundledDepsDir - каталог "deps" рядом с исполняемым файлом rech
// (установщик Windows кладёт туда include/ и lib/ библиотек, которых нет в
// обычном MinGW: Boehm GC, OpenSSL). Ищется относительно самого rech, не
// текущего каталога и не зашитого пути - установка может быть где угодно.
// "" - каталога нет.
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

// bundledDepsFlags - "-I<deps>/include" для компиляции и "-L<deps>/lib"
// для линковки, если каталог deps есть.
func bundledDepsFlags() (include, lib []string) {
	dir := bundledDepsDir()
	if dir == "" {
		return nil, nil
	}
	return []string{"-I" + filepath.Join(dir, "include")}, []string{"-L" + filepath.Join(dir, "lib")}
}
