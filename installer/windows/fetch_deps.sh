#!/bin/sh
# Готовые MinGW-w64 (UCRT) сборки библиотек, которых нет в обычном MinGW
# (WinLibs и др.), для rech-setup.exe. Официальные пакеты MSYS2 UCRT64 -
# та же UCRT и тот же mingw-w64, что у WinLibs. Берутся только статические
# .a (без .dll.a): программа пользователя - один exe без DLL.
#
# Состав комплекта:
#   Boehm GC        - любая программа с сущностью
#   OpenSSL         - https, TLS, шифрование
#   SQLite          - "БД" со схемой sqlite:
#   libpq           - "БД" со схемой postgres:// (с libpgcommon/libpgport;
#                     вместо libintl (LGPL) компилятор подставляет
#                     заглушки, сообщения libpq - английские)
#   nghttp2         - HTTP/2 и gRPC
#   zlib            - gzip gRPC-сообщений, зависимость libpng
#   libpng          - PNG-изображения
#   libjpeg-turbo   - JPEG-изображения
# Клиент MySQL/MariaDB не входит: статический libmariadbclient из MSYS2
# содержит плагин remote_io, импортирующий функции libcurl из DLL.
# Флаги линковки зависимостей статических архивов передаёт компилятор
# (internal/toolchain/bundled_deps.go).
#
# Версии и контрольные суммы зафиксированы; обновление - поменять обе.
# postgresql - линейка 18: libpgport линейки 19 использует memset_explicit,
# которого нет в mingw-w64 WinLibs.
# Результат: installer/windows/deps/{include,lib,licenses}. Нужны curl, tar
# с поддержкой zstd, objcopy из GNU binutils с поддержкой pe-x86-64.
set -eu
DIR="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
OUT="$DIR/deps"
CACHE="${RECH_DEPS_CACHE:-$DIR/.deps-cache}"
MIRROR="https://repo.msys2.org/mingw/ucrt64"

# имя пакета, sha256
PACKAGES="
mingw-w64-ucrt-x86_64-gc-8.2.12-2-any.pkg.tar.zst 85e4122c9a830e2add240cb35ec05359f7558aa6ced603a0d752b66c9f653dd5
mingw-w64-ucrt-x86_64-openssl-4.1.1-3-any.pkg.tar.zst 1359ca71bb15cabd8104a0421eaf88af72e3fbaec56c8789fcb28678908e9a12
mingw-w64-ucrt-x86_64-sqlite3-3.54.1-1-any.pkg.tar.zst 78dd93bdcc858b051ccd695395284c4a3f4147d54b1d67f54bc85696f45a90c2
mingw-w64-ucrt-x86_64-postgresql-18.7-2-any.pkg.tar.zst c51ff813af13e57807c9f3f3daf3cc0620f17cca03ec20481647b373adda0ab5
mingw-w64-ucrt-x86_64-nghttp2-1.72.0-1-any.pkg.tar.zst 040113a6fde57ce4f5891f5c7c1d96cca3df4576e6d6d3f285949e328c460ebc
mingw-w64-ucrt-x86_64-zlib-1.4-3-any.pkg.tar.zst 6fdf77245cf360cb487e5494178092fc6108fdc6271f8c058af84cf679be9356
mingw-w64-ucrt-x86_64-libpng-1.6.59-2-any.pkg.tar.zst 6cc296f5029220e1a226c4bc50294212b20ab8fcabeb00b5a002667f4a882edc
mingw-w64-ucrt-x86_64-libjpeg-turbo-3.2.2-1-any.pkg.tar.zst 9506260ab33fe5dcee87ae6832d8308f5978863ca968a2fdc6f8c5ceec434953
"
# Лицензии PostgreSQL в пакете MSYS2 нет - берётся из исходников той же версии.
PG_LICENSE_URL="https://raw.githubusercontent.com/postgres/postgres/REL_18_7/COPYRIGHT"
PG_LICENSE_SUM="3d6af92ff8a4c2cdf69afb1cf44edea727922f5cd0cf8b5f72b11cdecac8fdfd"

# fetch <url> <файл в кэше> <sha256>
fetch() {
    if [ ! -f "$CACHE/$2" ]; then
        echo "Скачиваю $2..."
        curl -fsSL --retry 3 -o "$CACHE/$2.part" "$1"
        mv "$CACHE/$2.part" "$CACHE/$2"
    fi
    echo "$3  $CACHE/$2" | sha256sum -c - >/dev/null || {
        echo "ошибка: контрольная сумма $2 не совпала" >&2
        exit 1
    }
}

mkdir -p "$CACHE"
rm -rf "$OUT" "$CACHE/x"
mkdir -p "$OUT/include" "$OUT/lib" "$OUT/licenses" "$CACHE/x"
echo "$PACKAGES" | while read -r name sum; do
    [ -n "$name" ] || continue
    fetch "$MIRROR/$name" "$name" "$sum"
    tar --zstd -xf "$CACHE/$name" -C "$CACHE/x"
done
fetch "$PG_LICENSE_URL" postgresql-18.7-COPYRIGHT "$PG_LICENSE_SUM"

U="$CACHE/x/ucrt64"
L="$U/share/licenses"
cd "$U/include"
cp -r gc.h gc openssl sqlite3.h libpq-fe.h libpq-events.h postgres_ext.h \
    nghttp2 zlib.h zconf.h png.h pngconf.h pnglibconf.h \
    jpeglib.h jconfig.h jmorecfg.h jerror.h "$OUT/include/"
cd "$U/lib"
cp libgc.a libssl.a libcrypto.a libsqlite3.a \
    libpq.a libpgcommon.a libpgcommon_shlib.a libpgport_shlib.a \
    libnghttp2.a libz.a libpng.a libjpeg.a "$OUT/lib/"
# libpq несёт свою реализацию части pthread (pthread-win32.c) с теми же
# именами, что у libwinpthread, которую gcc линкует статически: внутри
# libpq эти функции переименовываются в pq_pthread_*.
for f in pthread_self pthread_getspecific pthread_setspecific \
    pthread_mutex_init pthread_mutex_lock pthread_mutex_unlock; do
    echo "$f pq_$f"
done >"$CACHE/pq-pthread.syms"
objcopy --redefine-syms="$CACHE/pq-pthread.syms" "$OUT/lib/libpq.a"
rm -f "$CACHE/pq-pthread.syms"
cp "$U/share/doc/gc/README.md" "$OUT/licenses/bdwgc-README.md"
cp "$L/openssl/LICENSE" "$OUT/licenses/openssl-LICENSE.txt"
cp "$L/sqlite3/LICENSE" "$OUT/licenses/sqlite-LICENSE.txt"
cp "$CACHE/postgresql-18.7-COPYRIGHT" "$OUT/licenses/postgresql-COPYRIGHT.txt"
cp "$L/nghttp2/COPYING" "$OUT/licenses/nghttp2-COPYING.txt"
cp "$L/zlib/LICENSE" "$OUT/licenses/zlib-LICENSE.txt"
cp "$L/libpng/LICENSE" "$OUT/licenses/libpng-LICENSE.txt"
cp "$L/libjpeg-turbo/LICENSE.md" "$OUT/licenses/libjpeg-turbo-LICENSE.md"
cp "$L/libjpeg-turbo/README.ijg" "$OUT/licenses/libjpeg-turbo-README.ijg"
cd "$DIR"
rm -rf "$CACHE/x"
echo "Готово: $OUT"
