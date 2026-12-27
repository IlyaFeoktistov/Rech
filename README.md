# Rech (Речь)

Язык программирования, в котором русская грамматика, морфология и
словообразование становятся частью синтаксиса и семантики.

Компилятор собирает программу на Rech в нативный бинарник через C, тесты
и `rech test` исполняются встроенным интерпретатором. Руководство по языку
(введение, философия, весь синтаксис по порядку) -
[docs/MANUAL.md](docs/MANUAL.md); формальная спецификация того, что
компилятор принимает прямо сейчас - [docs/SPEC.md](docs/SPEC.md); формальная
грамматика (EBNF) того же самого - [docs/GRAMMAR.md](docs/GRAMMAR.md);
падежное согласование и естественный синтаксис для пользователей языка -
[docs/MORPHOLOGY.md](docs/MORPHOLOGY.md). Черновик синтаксиса для того, что
запланировано, но ещё не реализовано, -
[docs/GRAMMAR_DRAFT.md](docs/GRAMMAR_DRAFT.md); дизайн самого
морфологического движка (внутреннее устройство `internal/morph`) -
[docs/MORPHOLOGY_DESIGN.md](docs/MORPHOLOGY_DESIGN.md).

Компилятор встраивает словарные данные OpenCorpora (через gomorphy) -
атрибуция и условия лицензии CC BY-SA 4.0 - [NOTICE.md](NOTICE.md).

## Пример

`examples/основы/привет.rech`:

```
функция главная
{
    вывести "Привет, мир!"
}
```

Больше примеров, по темам, - в подпапках `examples/` (`основы/`,
`функции/`, `сущности/`).

## Установка

Проще всего - готовый пакет с [GitHub Releases](https://github.com/IlyaFeoktistov/Rech/releases/latest):
собирать самому ничего не нужно, **Go при этом не нужен вообще** - только
на время самой сборки пакета в CI, не пользователю.

- **Linux (`.deb`)** - `Depends` сам подтягивает компилятор и все
  опциональные библиотеки (Boehm GC, клиенты БД, OpenSSL, nghttp2, libpng,
  libjpeg) через `apt`, отдельно ничего доустанавливать не надо:
  ```sh
  sudo apt install ./rech_<версия>_amd64.deb
  ```
  Проверено на чистом `ubuntu:24.04` - после установки сразу собирает и
  запускает Rech-программу.
- **Windows** - скачать `rech-setup.exe` из релиза и запустить, обычный
  установщик без прав администратора (`%LOCALAPPDATA%\Rech\<X.Y>\bin`,
  добавляется в `PATH` пользователя). Линейки (0.3, 0.4, …) ставятся
  рядом, патч-релиз обновляет свою. `rech` — последняя установленная,
  любая другая доступна по номеру: `rech0.3`, `rech0.4`.
- **macOS (Homebrew)** - `brew` сам ставит и компилятор Go (только как
  build-зависимость самой formula, не то, о чём нужно думать), и все
  библиотеки:
  ```sh
  # современный Homebrew ставит formula только из tap'а, не по пути к файлу
  brew tap-new --no-git local/rech
  cp installer/macos/rech.rb "$(brew --repository)/Library/Taps/local/homebrew-rech/Formula/"
  brew install --HEAD local/rech/rech
  ```
  **Не проверено** на настоящем macOS/Homebrew (нет такой машины) -
  написана по документированному формату formula, тем же уровнем доверия,
  что и непроверенные ветки Windows-установщика ниже.

Ни один из трёх способов не требует ставить Go/C-компилятор/библиотеки
самому - зависимости, которые всё равно нужны для СБОРКИ Rech-программ
(не самого `rech`), устанавливает пакетный менеджер (`apt`/`brew`) вместе
с самим `rech`, за один шаг.

### Собрать из исходников (нужен Go)

Для не-Debian дистрибутивов, других архитектур или если хочется собрать
самому - `rech` собирается из исходников этого репозитория, но тогда
[Go](https://go.dev/dl/) 1.25+ уже нужен:

- **Linux/macOS** - проверяет (не ставит) C-компилятор и внешние
  библиотеки, подсказывает команду установки для каждой отсутствующей:
  ```sh
  sh installer/unix/install.sh                # в ~/.local/bin
  sh installer/unix/install.sh --prefix=/usr/local/bin   # системно (нужен sudo мимо самого скрипта)
  ```
- **Windows** - `installer/windows/setup.nsi` (нужны Go и
  [NSIS](https://nsis.sourceforge.io/) - `winget install NSIS.NSIS`):
  ```powershell
  powershell -File installer\windows\build.ps1   # соберёт rech.exe и rech-setup.exe
  .\rech-setup.exe                               # обычный установщик, без прав admin
  ```
  Базовая часть (C-компилятор, PATH, деинсталлятор) собрана и проверена
  вручную на настоящем Windows; пробы библиотек (Boehm GC/OpenSSL/nghttp2/
  libpng/libjpeg/клиенты БД) - НЕТ, только скомпилированы через `makensis`
  и проверены логикой, реального Windows под рукой не было.
  `installer/windows/build.ps1` запускается НА Windows; собрать
  `rech-setup.exe` можно и с Linux/macOS/WSL - `make windows-installer`
  (нужен `makensis` в `PATH` - кросс-платформенный, тот же пакет NSIS).
- Или собрать сам `.deb`/`rech-setup.exe` из исходников этого репозитория
  (то же, что скачивается с Releases, только руками) - `make deb`/`make
  windows-installer`/`make installers` (обе сразу).

Ни install.sh, ни setup.nsi не тянут за собой C-компилятор/внешние
библиотеки сами - только проверяют их и подсказывают, что поставить (см.
"Зависимости для сборки" ниже) - это внешние зависимости самой ОС,
отдельные от Rech.

Собрать и установить вручную (то же самое, что делают скрипты выше, но
руками - см. "Установка бинарника `rech` глобально" ниже) или через `go
run ./cmd/rech ...` без установки вовсе - тоже можно, см. дальше.

## Зависимости для сборки

| Что | Зачем | Нужно всегда? |
| --- | --- | --- |
| [Go](https://go.dev/dl/) 1.25+ | собрать сам компилятор `rech` (этот репозиторий - на Go) | да, один раз при установке/пересборке `rech` |
| C-компилятор (`cc`/`clang`/`gcc` в `PATH`, либо `$CC`) | `rech build`/`rech run` транспилирует Rech в C и вызывает системный компилятор для финальной сборки бинарника | да, для КАЖДОЙ сборки Rech-программы |
| Boehm GC (`libgc`) | сборщик мусора для сгенерированного C - нужен любой программе хотя бы с одной ссылочной `сущность`/`класс` (раздел "Сущности", `docs/SPEC.md`) | нет - только программе с `сущность`/`класс`; `структура` и программы совсем без сущностей не требуют |
| `git` в `PATH` | `rech install`/`rech build`/`rech run` скачивают внешние зависимости проекта (`.rechproj`, секция "зависимости:") через `git clone` | нет - только у проекта с непустой секцией "зависимости:" |
| Клиентские библиотеки БД (`libsqlite3`/`libpq`/`libmysqlclient`, все три сразу) | единый `БД` ("подключиться_к_бд"/"запросить"/"выполнить"/"закрыть_бд", `docs/SPEC.md`, "БД") - какая из трёх реально понадобится, решает схема строки подключения в рантайме, компилятор линкует все три безусловно | нет - только программе, использующей `БД` |
| OpenSSL (`libssl`/`libcrypto`) | TLS (`слушать_tcp_защищённо`, HTTPS-клиент) и симметричное шифрование (`зашифровать`/`расшифровать`, AES-256-GCM), а также асимметричная подпись (`сгенерировать_приватный_ключ`/`подписать`/`проверить_подпись`) | нет - только программе, использующей одну из этих функций |
| nghttp2 | HTTP/2- и gRPC-транспорт (`http2_*`/`grpc_*`/`слушать_grpcs`) | нет - только программе, использующей одну из этих функций |
| libpng | `декодировать_изображение`/`закодировать_изображение` с `ФорматИзображения.PNG` | нет - только программе, работающей с PNG |
| libjpeg | `декодировать_изображение`/`закодировать_изображение` с `ФорматИзображения.JPEG` | нет - только программе, работающей с JPEG |

Сам компилятор `rech` (Go-бинарник) не требует Boehm GC - только
программы, которые ОН собирает через `cc`/`clang`/`gcc`. Установка `libgc`
по ОС/пакетному менеджеру:

- Debian/Ubuntu - `apt install libgc-dev`.
- Fedora - `dnf install gc-devel`.
- macOS (Homebrew) - `brew install bdw-gc`.
- **Windows** - ставить отдельно не нужно: `rech-setup.exe` несёт готовые
  статические MinGW-сборки Boehm GC, OpenSSL, SQLite, libpq (PostgreSQL),
  nghttp2, zlib, libpng и libjpeg-turbo (каталог `deps` рядом с `rech.exe`,
  `installer/windows/fetch_deps.sh`, лицензии - в `deps/licenses`), `rech`
  подключает их сам, и собранная программа не требует их DLL. Нужен
  только C-компилятор: `winget install BrechtSanders.WinLibs.POSIX.UCRT`.
  Вне комплекта только клиент MySQL (`vcpkg install libmysql`). HTTPS на
  Windows проверяет сертификаты средствами самой Windows, как браузер.

Установка клиентских библиотек БД по ОС/пакетному менеджеру (нужны только
их `-dev`-пакеты - именно они дают линковщику `-lsqlite3`/`-lpq`/
`-lmysqlclient`, версия самой клиентской библиотеки не обязана совпадать с
версией СУБД, к которой подключается программа):

- Debian/Ubuntu - `apt install libsqlite3-dev libpq-dev libmysqlclient-dev`
  (или `default-libmysqlclient-dev`, если пакет с точным именем недоступен).
- Fedora - `dnf install sqlite-devel libpq-devel mysql-devel` (или
  `community-mysql-devel`/`mariadb-connector-c-devel` - см. свой репозиторий).
- macOS (Homebrew) - `brew install sqlite postgresql mysql-client`.
- Windows - SQLite и libpq входят в комплект `rech-setup.exe`; клиент MySQL -
  `vcpkg install libmysql`.

Установка OpenSSL/nghttp2/libpng/libjpeg по ОС/пакетному менеджеру (тоже
нужны `-dev`-пакеты, не только рантайм-библиотеки):

- Debian/Ubuntu - `apt install libssl-dev libnghttp2-dev libpng-dev libjpeg-dev`.
- Fedora - `dnf install openssl-devel libnghttp2-devel libpng-devel libjpeg-turbo-devel`.
- macOS (Homebrew) - `brew install openssl@3 nghttp2 libpng jpeg` (голое
  "openssl" - больше не formula в современном Homebrew, только версионные
  "openssl@3"/"openssl@1.1").
- Windows - входят в комплект `rech-setup.exe` (см. Boehm GC выше).

## Сборка и запуск

Без установки - собрать и сразу запустить пример через `go run`:

```sh
go run ./cmd/rech run examples/основы/привет.rech
```

Вывод:

```
Привет, мир!
```

Отдельно собрать бинарник без запуска:

```sh
go run ./cmd/rech build examples/основы/привет.rech
```

Компилятор соберёт бинарник `examples/основы/привет`. Промежуточный
`.c`-файл по умолчанию удаляется после успешной сборки - добавьте
`--keep-c`, если хотите посмотреть, во что компилируется программа:

```sh
go run ./cmd/rech build --keep-c examples/основы/привет.rech
```

### Файл проекта (`.rechproj`)

`rech init [имя]` создаёт заготовку проекта - `исходники/главный.rech` и
манифест `<имя>.rechproj` (имя по умолчанию - имя текущего каталога; пути в
манифесте - на русском, как и остальной язык):

```sh
rech init hello
```

```
проект:
  имя: hello
  версия: 0.1.0

файлы:
  исходники: исходники/**/*.rech
  главный: исходники/главный.rech
  выход: сборка

сборка:
  режим: отладка
  платформа: текущая
```

`rech build`/`rech run` без пути ищут единственный `*.rechproj` в текущем
каталоге, либо принимают путь к нему явно (`rech build hello.rechproj`) -
собранный бинарник кладётся в каталог из поля `выход`, под именем `имя`.
`режим: отладка` (по умолчанию) - стек вызовов при аварийном завершении и
отладочная информация для gdb/lldb по строкам `.rech`; `режим: релиз` (или
флаг `--release`) - оптимизированная программа без отладочной информации и
стека вызовов. Сгенерированный `.c` оставляет `сохранять_си: истина` (или
`--keep-c`). `платформа` - `текущая`, `linux`, `windows`, `macos` или
`unix`: несовпадение с системой, на которой идёт сборка, - понятная ошибка
(кросс-компиляции нет). Поле `исходники` - для будущих шагов и
внешних инструментов вроде подсветки в VS Code, сама сборка сейчас идёт от
`главный` через `использовать` (docs/SPEC.md, раздел 10).

### Отладка (`rech debug`)

`rech debug` - сервер [Debug Adapter Protocol](https://microsoft.github.io/debug-adapter-protocol/)
по stdin/stdout: точки останова, continue/шаг через/шаг внутрь/шаг наружу,
стек вызовов, просмотр локальных переменных/полей сущностей, вычисление
произвольных выражений в остановленном кадре. Исполняет программу через
интерпретатор (`internal/interp`), не через `gdb`/`lldb` на скомпилированной
программе - без DWARF/`#line`-директив, одинаково работает на всех
платформах. Не предназначен для запуска вручную из терминала - им
пользуется расширение [`rech-vscode`](https://github.com/IlyaFeoktistov/rech-vscode)
(кнопка "Rech: отладить" или `launch.json`).

### Установка бинарника `rech` глобально (вручную)

`go run ./cmd/rech ...` каждый раз пересобирает компилятор из исходников -
удобно при разработке самого компилятора, но не для повседневного `rech
build`/`run` из любого каталога. Установщики из раздела "Установка" выше
делают то же самое автоматически - этот раздел - то же самое руками, если
установщик по какой-то причине не подходит. Чтобы получить обычную команду
`rech` в `PATH`:

```sh
go build -o rech ./cmd/rech
```

Дальше переместите получившийся бинарник `rech` (или `rech.exe` на Windows) в
каталог, уже входящий в `PATH`, либо добавьте каталог с ним в `PATH`:

```sh
# Linux/macOS - вариант "положить в системный каталог" (нужны права root):
sudo mv rech /usr/local/bin/rech

# либо вариант "без sudo" - положить в личный каталог и один раз добавить
# его в PATH (в ~/.bashrc/~/.zshrc):
mkdir -p ~/bin && mv rech ~/bin/
echo 'export PATH="$HOME/bin:$PATH"' >> ~/.bashrc   # или ~/.zshrc
```

```powershell
# Windows (PowerShell) - положить рядом с другими пользовательскими
# инструментами и один раз добавить каталог в PATH:
Move-Item rech.exe "$HOME\bin\rech.exe"
[Environment]::SetEnvironmentVariable("Path", "$env:Path;$HOME\bin", "User")
```

После этого (открыв новый терминал) `rech` работает из любого каталога:

```sh
rech version
rech build examples/основы/привет.rech
```

Имена `.rech`-файлов - только строчные буквы и `_` (`имя_файла.rech`, без
заглавных букв) и обязательно в форме Unicode NFC - подробности и мотивация
в [docs/SPEC.md](docs/SPEC.md#1-кодировка-и-имена-файлов). Если репозиторий
только что клонирован, разово выполните `git config core.quotepath false`
(без `--global`) - иначе `git status` печатает кириллические пути
восьмеричными escape-кодами.

## Документация как сайт (MkDocs)

`docs/MANUAL.md`/`docs/SPEC.md`/`docs/GRAMMAR.md`/`docs/MORPHOLOGY.md`
читаются и как обычный markdown на GitHub, но их же можно собрать в
навигируемый сайт (боковое меню по главам, поиск, тёмная/светлая тема) -
[MkDocs](https://www.mkdocs.org/) с темой
[Material](https://squidfunk.github.io/mkdocs-material/).

Нужен Python 3 - зависимость только у этого сайта, самого компилятора
`rech` не касается. Одноразовая настройка (виртуальное окружение, чтобы не
трогать системный Python):

```sh
python3 -m venv .venv-docs
.venv-docs/bin/pip install -r requirements-docs.txt
```

Дальше, из корня репозитория (`make` сам создаст `.venv-docs` при первом
запуске, если его ещё нет):

```sh
make docs         # собрать статический сайт в site/
make docs-serve   # локальный live-просмотр с автообновлением (http://127.0.0.1:8000)
make docs-image   # то же самое, в Docker-образе с nginx (docs.Dockerfile)
```

Docker-образ (`make docs-image`) - тот же, что публикует
`.github/workflows/docs.yml` в GHCR (`ghcr.io/ilyafeoktistov/rech-docs`)
при каждом мерже в `main` - его монтирует под путём `/docs` сайт языка
([rechlang-site](https://github.com/IlyaFeoktistov/rechlang-site)/
[kubernetes-манифесты](https://github.com/IlyaFeoktistov/rech-kubernetes)).

Или теми же командами напрямую, без `make`:

```sh
.venv-docs/bin/mkdocs build
.venv-docs/bin/mkdocs serve
```

`site/` и `.venv-docs/` - в `.gitignore`, не коммитятся.

## Структура проекта

Подробный гид "как вносить изменения в компилятор" (что в каком порядке
трогать, частые ловушки, как тестировать) - [DEVELOPMENT.md](DEVELOPMENT.md).
Как оформить готовое изменение в PR и как устроен сам выпуск версии -
[RELEASING.md](RELEASING.md). Здесь - только карта каталогов.

Пайплайн компиляции (`cmd/rech` -> `internal/lexer` -> `internal/morph` ->
`internal/parser`/`internal/ast` -> `internal/module` -> `internal/semantic`/
`internal/ir` -> `internal/backend/cbackend` **и** `internal/interp` -
оба должны давать одинаковый наблюдаемый результат на любой программе):

```
cmd/rech/                  - CLI (build/run/test/debug/lsp/install/init/version)
internal/lexer/            - лексер (кириллица в идентификаторах и ключевых словах)
internal/morph/            - морфологический движок (склонение ключевых слов, OpenCorpora/gomorphy)
internal/parser/           - парсер (токены -> AST)
internal/ast/               - синтаксическое дерево, не зависящее от backend'а
internal/module/           - "использовать ... из" - связывание многофайловых проектов в один AST
internal/semantic/         - типизация/видимость/проверки, сборка internal/ir.Program
internal/ir/                - промежуточное представление, общее для обоих backend'ов
internal/backend/cbackend/ - генерация C из IR (единственный путь к нативному бинарнику)
internal/interp/           - дерево-обходящий интерпретатор (rech test/rech debug/rech lsp)
internal/builtins/         - реестр встроенных функций (имена/сигнатуры, общий для семантики/обоих backend'ов)
internal/rtmsg/            - тексты рантайм-сообщений/ошибок, общие между cbackend и interp
internal/dbscheme/         - разбор схемы строки подключения "БД" (sqlite/postgres/mysql)
internal/structtag/        - разбор тегов полей (`` `json:...` ``)
internal/compiler/         - интерфейсы Frontend/Backend/Toolchain, связывание пайплайна
internal/toolchain/        - вызов системного cc/clang/gcc, условная линковка библиотек
internal/project/          - разбор манифеста `.rechproj`
internal/pkgfetch/         - скачивание внешних зависимостей проекта (секция "зависимости:", `rech install`)
internal/testrunner/       - `rech test`
internal/format/           - канонический отступ исходника (`rech fmt`)
internal/protoimport/      - импорт ".proto"-контракта в Rech-сущности с тегами `protobuf:N` (`rech proto`)
internal/lsp/              - language server (`rech lsp`) - автодополнение/hover/definition
internal/dap/               - типы Debug Adapter Protocol
internal/debugadapter/     - сервер DAP (`rech debug`) поверх internal/interp
internal/rpcframe/         - общий транспортный кадр LSP/DAP (Content-Length + JSON)
internal/debug/            - дамп AST/IR для отладки самого компилятора
internal/version/          - версия компилятора (см. `rech version`)
installer/unix/            - install.sh (Linux/macOS, только собирает и проверяет)
installer/windows/         - setup.nsi/build.ps1/build.sh (Windows, без прав admin)
installer/linux/deb/       - настоящий .deb (apt/dpkg ставит зависимости сам)
installer/macos/           - Homebrew formula (не проверена - нет macOS)
examples/                  - примеры программ на Rech, по тематическим подпапкам
docs/MANUAL.md             - руководство по языку для пользователя (учебник)
docs/SPEC.md               - формальная спецификация того, что реализовано прямо сейчас
docs/GRAMMAR.md            - формальная грамматика (EBNF) того же самого
docs/MORPHOLOGY.md         - падежное согласование и естественный синтаксис для пользователей
docs/GRAMMAR_DRAFT.md      - черновик синтаксиса для того, что запланировано (не публикуется)
docs/MORPHOLOGY_DESIGN.md  - дизайн морфологического движка, internal/morph (не публикуется)
```

## Архитектура

```
RECH -> Lexer -> Morphology -> Parser -> AST -> Module linking -> Semantic analysis -> IR
                                                                                          |
                                                                Rech-программа целиком (все "использовать")
                                                                                          |
                                                                   +----------------------+----------------------+
                                                                   |                                             |
                                                              C backend                                   Interpreter
                                                          (internal/backend/cbackend)                  (internal/interp)
                                                                   |                                             |
                                                              GCC/Clang/MSVC                    rech test / rech debug (DAP) / rech lsp
                                                                   |
                                                            Native executable
```

AST и IR не зависят от C - C backend первый (и единственный путь к
нативному бинарнику), но не единственный ПОТРЕБИТЕЛЬ IR: интерпретатор -
второй, полноправный потребитель того же IR, не урезанная копия
компилятора - он приводит в действие `rech test`, отладчик (`rech debug`,
DAP) и language server (`rech lsp`). Оба backend'а обязаны давать
идентичный наблюдаемый результат на любой программе - это стандартное
требование к каждой новой фиче языка (подробнее - [DEVELOPMENT.md](DEVELOPMENT.md)).
