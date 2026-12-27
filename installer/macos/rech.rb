# Homebrew formula для rech - в отличие от installer/unix/install.sh
# (собирает и только ПРОВЕРЯЕТ внешние библиотеки), depends_on ниже
# заставляет brew САМ поставить все нужные библиотеки перед сборкой.
#
# НЕ ПРОВЕРЕНО на настоящем macOS/Homebrew (в этом окружении их нет) - ни
# синтаксис (ruby -c), ни `brew audit`, ни реальная установка. Собрана по
# документированному формату Homebrew formula, тем же уровнем доверия, что
# и остальные непроверенные Windows-ветки installer/windows/setup.nsi (см.
# README.md).
#
# Релизных тегов у проекта пока нет - только HEAD-сборка (нет url/sha256
# на tarball). Как только появится тег вида vX.Y.Z, formula стоит
# дополнить настоящими url/sha256 для стабильной (не --HEAD) установки.
#
# Установка (после публикации репозитория):
#   brew tap-new --no-git local/rech
#   cp installer/macos/rech.rb "$(brew --repository)/Library/Taps/local/homebrew-rech/Formula/"
#   brew install --HEAD local/rech/rech
# (по пути к файлу Homebrew 4.x formula больше не ставит - "Invalid tap name")
class Rech < Formula
  desc "Компилятор языка программирования Rech (транспилирует в C)"
  homepage "https://github.com/IlyaFeoktistov/Rech"
  license "MIT"
  head "https://github.com/IlyaFeoktistov/Rech.git", branch: "main"

  depends_on "go" => :build
  depends_on "bdw-gc"
  depends_on "openssl@3"
  depends_on "nghttp2"
  depends_on "libpng"
  depends_on "jpeg-turbo"
  depends_on "sqlite"
  depends_on "libpq"
  depends_on "mysql-client"

  def install
    version_str = "#{version}"
    if build.head?
      base = File.read("internal/version/version.go")[/^var Version = "([^"]+)"/, 1]
      version_str = "#{base}+git#{Utils.git_head[0, 7]}"
    end
    system "go", "build", "-ldflags",
           "-X github.com/IlyaFeoktistov/Rech/internal/version.Version=#{version_str}",
           "-o", bin/"rech", "./cmd/rech"
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/rech version")
  end
end
