#!/bin/sh
# Готовые MinGW-w64 (UCRT) сборки библиотек, которых нет в обычном MinGW
# (WinLibs и др.), для rech-setup.exe: Boehm GC (нужен любой программе с
# сущностью) и OpenSSL (https, шифрование). Официальные пакеты MSYS2
# UCRT64 - та же UCRT и тот же mingw-w64, что у WinLibs. Берутся только
# статические .a (без .dll.a): программа пользователя - один exe без DLL.
# Версии и контрольные суммы зафиксированы; обновление - поменять обе.
# Результат: installer/windows/deps/{include,lib,licenses}. Нужны curl, tar
# с поддержкой zstd.
set -eu
DIR="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
OUT="$DIR/deps"
CACHE="${RECH_DEPS_CACHE:-$DIR/.deps-cache}"
MIRROR="https://repo.msys2.org/mingw/ucrt64"

# имя пакета, sha256
PACKAGES="
mingw-w64-ucrt-x86_64-gc-8.2.12-2-any.pkg.tar.zst 85e4122c9a830e2add240cb35ec05359f7558aa6ced603a0d752b66c9f653dd5
mingw-w64-ucrt-x86_64-openssl-4.1.1-3-any.pkg.tar.zst 1359ca71bb15cabd8104a0421eaf88af72e3fbaec56c8789fcb28678908e9a12
"

mkdir -p "$CACHE"
rm -rf "$OUT" "$CACHE/x"
mkdir -p "$OUT/include" "$OUT/lib" "$OUT/licenses" "$CACHE/x"
echo "$PACKAGES" | while read -r name sum; do
    [ -n "$name" ] || continue
    if [ ! -f "$CACHE/$name" ]; then
        echo "Скачиваю $name..."
        curl -fsSL --retry 3 -o "$CACHE/$name.part" "$MIRROR/$name"
        mv "$CACHE/$name.part" "$CACHE/$name"
    fi
    echo "$sum  $CACHE/$name" | sha256sum -c - >/dev/null || {
        echo "ошибка: контрольная сумма $name не совпала" >&2
        exit 1
    }
    tar --zstd -xf "$CACHE/$name" -C "$CACHE/x"
done
U="$CACHE/x/ucrt64"
cp -r "$U/include/gc.h" "$U/include/gc" "$U/include/openssl" "$OUT/include/"
cp "$U/lib/libgc.a" "$U/lib/libssl.a" "$U/lib/libcrypto.a" "$OUT/lib/"
cp "$U/share/doc/gc/README.md" "$OUT/licenses/bdwgc-README.md"
cp "$U/share/licenses/openssl/LICENSE" "$OUT/licenses/openssl-LICENSE.txt"
rm -rf "$CACHE/x"
echo "Готово: $OUT"
