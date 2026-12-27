#!/bin/sh
# POSIX-аналог build.ps1 - кросс-собирает rech.exe и rech-setup.exe С
# Linux/macOS/WSL (go и makensis кросс-платформенны, PowerShell не нужен).
# build.ps1 остаётся для запуска НА настоящем Windows - этот скрипт не
# заменяет его, а добавляет путь для тех, кто режет релиз не с Windows.
set -eu

REPO_ROOT="$(CDPATH= cd -- "$(dirname -- "$0")/../.." && pwd)"

fail() {
    echo "ошибка: $1" >&2
    exit 1
}

command -v go >/dev/null 2>&1 || fail "не найден Go"
command -v makensis >/dev/null 2>&1 || fail "не найден makensis (NSIS) - sudo apt install nsis / winget install NSIS.NSIS"

BASE_VERSION="$(sed -n 's/^var Version = "\(.*\)"$/\1/p' "$REPO_ROOT/internal/version/version.go")"
[ -n "$BASE_VERSION" ] || fail "не удалось прочитать internal/version/version.go"
GIT_SHA="$(cd "$REPO_ROOT" && git rev-parse --short HEAD 2>/dev/null || echo unknown)"
# Сборка ровно с тега vБАЗА (релиз) - версия без хеша; любая другая
# (промежуточная) - "БАЗА+git<sha>". GITHUB_REF_NAME - на случай, если
# в клоне CI нет самого тега. VERSION из окружения перекрывает оба.
if git -C "$REPO_ROOT" describe --exact-match --tags --match "v$BASE_VERSION" HEAD >/dev/null 2>&1 \
    || [ "${GITHUB_REF_NAME:-}" = "v$BASE_VERSION" ]; then
    DEFAULT_VERSION="$BASE_VERSION"
else
    DEFAULT_VERSION="${BASE_VERSION}+git${GIT_SHA}"
fi
VERSION="${VERSION:-$DEFAULT_VERSION}"

echo "Building rech.exe (версия $VERSION)..."
(cd "$REPO_ROOT" && GOOS=windows GOARCH=amd64 go build \
    -ldflags "-X github.com/IlyaFeoktistov/Rech/internal/version.Version=$VERSION" \
    -o installer/windows/rech.exe ./cmd/rech)

echo "Fetching bundled libraries (Boehm GC, OpenSSL)..."
"$REPO_ROOT/installer/windows/fetch_deps.sh"
echo "Building rech-setup.exe..."
# Линейка X.Y - каталог установки %LOCALAPPDATA%\Rech\<X.Y>\bin (см. setup.nsi).
RECH_LINE="$(echo "$BASE_VERSION" | cut -d. -f1-2)"
(cd "$REPO_ROOT/installer/windows" && makensis -DRECH_LINE="$RECH_LINE" -DRECH_VERSION="$VERSION" setup.nsi)

echo "Done: $REPO_ROOT/rech-setup.exe"
