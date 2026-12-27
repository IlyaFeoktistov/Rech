; Установщик Rech для Windows - без admin (RequestExecutionLevel user):
; кладёт rech.exe в %LOCALAPPDATA%\Rech\<X.Y>\bin и добавляет этот каталог в
; PATH ПОЛЬЗОВАТЕЛЯ (HKCU\Environment, не системный - системный требует admin).
;
; Линейки X.Y (0.3, 0.4, ...) ставятся рядом, патч-релиз перезаписывает свою
; линейку. Команде rech отвечает последняя установленная: при установке из
; PATH убираются все каталоги под %LOCALAPPDATA%\Rech\ и добавляется свой;
; остальные линейки остаются на диске и запускаются полным путём. Каталог
; %LOCALAPPDATA%\Rech\bin (установка без линейки) удаляется. Деинсталлятор
; линейки убирает из PATH только свой каталог. RECH_LINE и RECH_VERSION
; передаёт build.sh (makensis -D...).
;
; Каждая установленная линейка доступна и по имени с номером - rech0.3,
; rech0.4: шим %LOCALAPPDATA%\Rech\shims\rech<X.Y>.cmd запускает rech.exe
; своей линейки (копия exe не годится - rech ищет deps рядом с собой).
; Каталог shims всегда в PATH, пока в нём есть хоть один шим.
; Не устанавливает C-компилятор/внешние библиотеки сам (Rech транспилирует
; в C и требует их для финальной сборки, см. README.md, "Зависимости для
; сборки") - только проверяет наличие и предупреждает, если чего-то не
; нашлось, установка не прерывается ни при каких предупреждениях.
;
; Собрать: положить rech.exe (go build -o rech.exe ./cmd/rech, GOOS=windows)
; рядом с этим файлом, затем "makensis setup.nsi" - см. build.ps1.
;
; PATH длиннее, чем помещается в строку NSIS (NSIS_MAX_STRLEN), не
; изменяется вовсе - иначе записался бы обрезанным; установщик просит
; добавить каталог вручную.
;
; Boehm GC и OpenSSL идут в комплекте (deps рядом с rech.exe, fetch_deps.sh).
; Проверка остальных внешних библиотек (nghttp2/libpng/libjpeg/клиентов БД) - тем же принципом probe-компиляции/линковки, что и
; installer/unix/install.sh: крошечный probe.c компилируется и линкуется
; уже найденным компилятором ($CCTOOL) с нужным заголовком (если он у
; библиотеки настоящий, как у OpenSSL/nghttp2/PNG/JPEG - см. package doc
; internal/backend/cbackend) и "-l<имя>" - неудача компиляции/линковки
; значит библиотека отсутствует. В ОТЛИЧИЕ от Unix-версии, НЕ проверено
; вручную на настоящем Windows (нет тестовой машины под рукой) - написано
; по документированному
; поведению NSIS/nsExec, тем же уровнем доверия, что и остальные
; Windows-специфичные ветки этого компилятора, где нет возможности
; проверить их здесь и сейчас.

!include "LogicLib.nsh"

; Name/OutFile/Unicode/SetCompressor - header-уровневые директивы NSIS,
; обязаны идти ДО любых Var/Function/Section (иначе makensis падает
; "Can't change target architecture after data already got compressed or
; header already changed!" - живой найденный баг при первой сборке этого
; файла: раньше Var/Function-блоки ниже (StrContains) шли ДО этого блока,
; и это НЕ ломалось - именно НОВЫЕ Function-блоки в этой правке (ProbeLib/
; ProbeLibTwoHeaders) - и только вместе с уже присутствовавшим Var - сами
; по себе заставляют makensis зафиксировать stub раньше, чем "Unicode
; true"/"SetCompressor" успевают сработать).
!ifndef RECH_LINE
    !error "не задан RECH_LINE (makensis -DRECH_LINE=X.Y) - собирать через build.sh"
!endif
!ifndef RECH_VERSION
    !define RECH_VERSION "${RECH_LINE}"
!endif

Name "Rech ${RECH_LINE}"
OutFile "..\..\rech-setup.exe"
InstallDir "$LOCALAPPDATA\Rech\${RECH_LINE}\bin"
RequestExecutionLevel user
Unicode true
SetCompressor /SOLID lzma

!define UNINST_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\Rech ${RECH_LINE}"
!define SHIMS_DIR "$LOCALAPPDATA\Rech\shims"

Page instfiles
UninstPage uninstConfirm
UninstPage instfiles

!define WM_WININICHANGE 0x001A
!define HWND_BROADCAST 0xFFFF

Var CCTOOL       ; имя сработавшего компилятора (cc/gcc/clang) или "" - не найден
Var PROBE_HEADERS ; список заголовков через пробел для очередной пробы, "" - без заголовка
Var PROBE_LIBFLAGS ; флаги линковщика очередной пробы, например "-lgc"
Var PROBE_RESULT ; "1" - найдена, "0" - не найдена, заполняется ProbeLib
Var MISSING_HINTS ; накопленный текст предупреждений о ненайденных библиотеках

; PathWithout - убирает из PATH сегменты, лежащие внутри каталога-префикса.
; Вход (стек): PATH, затем префикс с завершающим "\"; выход (стек): новый
; PATH. Сегмент совпадает, если "сегмент\" начинается с префикса - и сам
; каталог, и вложенные; сравнение без учёта регистра (StrCmp). Пустые
; сегменты (";;") выбрасываются.
!macro PathWithoutFunc un
Function ${un}PathWithout
    Exch $R0 ; префикс
    Exch
    Exch $R1 ; PATH
    Push $R2 ; результат
    Push $R3 ; текущий сегмент
    Push $R4 ; символ
    Push $R5 ; длина префикса
    Push $R6 ; начало сегмента

    StrCpy $R2 ""
    StrCpy $R3 ""
    StrLen $R5 $R0

    loop:
        StrCpy $R4 $R1 1
        StrCpy $R1 $R1 "" 1
        StrCmp $R4 ";" segment
        StrCmp $R4 "" segment
        StrCpy $R3 "$R3$R4"
        Goto loop

    segment:
        StrCpy $R6 "$R3\" $R5
        ${If} $R3 != ""
        ${AndIf} $R6 != $R0
            ${If} $R2 == ""
                StrCpy $R2 $R3
            ${Else}
                StrCpy $R2 "$R2;$R3"
            ${EndIf}
        ${EndIf}
        StrCpy $R3 ""
        StrCmp $R4 "" done loop

    done:
        StrCpy $R0 $R2
        Pop $R6
        Pop $R5
        Pop $R4
        Pop $R3
        Pop $R2
        Pop $R1
        Exch $R0
FunctionEnd
!macroend
!insertmacro PathWithoutFunc ""
!insertmacro PathWithoutFunc "un."

; PathFits - "1" в $0, если строка $1 (значение PATH) гарантированно
; прочитана целиком: её длина меньше NSIS_MAX_STRLEN - 1.
!macro PathFitsCheck
    StrLen $2 $1
    IntOp $3 ${NSIS_MAX_STRLEN} - 2
    ${If} $2 < $3
        StrCpy $0 "1"
    ${Else}
        StrCpy $0 "0"
    ${EndIf}
!macroend

; ProbeLib - пробует скомпилировать и слинковать "$PLUGINSDIR\rech_probe.c"
; (пуст, кроме нужных #include из $PROBE_HEADERS и пустой "main") через
; $CCTOOL с флагами $PROBE_LIBFLAGS - неудача (ненулевой код возврата
; компилятора) значит недостающий заголовок ИЛИ саму библиотеку линковщик
; не нашёл. Результат - $PROBE_RESULT ("1"/"0"). $PLUGINSDIR - временный
; каталог самого NSIS-инсталлятора, очищается им же автоматически после
; завершения установки - отдельной очистки за собой (в отличие от
; install.sh, где это ручной "trap ... EXIT") не требуется, но probe.c/
; probe.exe всё равно удаляются явно, чтобы не путаться при повторных
; пробах внутри одной установки.
Function ProbeLib
    FileOpen $0 "$PLUGINSDIR\rech_probe.c" w
    ${If} $PROBE_HEADERS != ""
        FileWrite $0 "#include <$PROBE_HEADERS>$\r$\n"
    ${EndIf}
    FileWrite $0 "int main(void) { return 0; }$\r$\n"
    FileClose $0

    nsExec::ExecToStack '"$CCTOOL" "$PLUGINSDIR\rech_probe.c" $PROBE_LIBFLAGS -o "$PLUGINSDIR\rech_probe.exe"'
    Pop $0

    Delete "$PLUGINSDIR\rech_probe.c"
    Delete "$PLUGINSDIR\rech_probe.exe"

    ${If} $0 == "0"
        StrCpy $PROBE_RESULT "1"
    ${Else}
        StrCpy $PROBE_RESULT "0"
    ${EndIf}
FunctionEnd

; ProbeLibTwoHeaders - "#include" не поддерживает несколько заголовков через
; пробел в одной строке (в отличие от install.sh, где "for h in $headers"
; пишет одну строку "#include <...>" на каждый) - для jpeglib.h (нужен
; "stdio.h" ДО себя, см. package doc internal/backend/cbackend/jpeg.go, тот
; же порядок, что cbackend эмитирует в сгенерированном C) FileWrite вызван
; дважды напрямую в самом месте пробы вместо ещё одного параметра ProbeLib -
; единственный такой случай, заводить отдельный список ради одной пробы не
; стоит.
Function ProbeLibTwoHeaders
    FileOpen $0 "$PLUGINSDIR\rech_probe.c" w
    FileWrite $0 "#include <stdio.h>$\r$\n"
    FileWrite $0 "#include <$PROBE_HEADERS>$\r$\n"
    FileWrite $0 "int main(void) { return 0; }$\r$\n"
    FileClose $0

    nsExec::ExecToStack '"$CCTOOL" "$PLUGINSDIR\rech_probe.c" $PROBE_LIBFLAGS -o "$PLUGINSDIR\rech_probe.exe"'
    Pop $0

    Delete "$PLUGINSDIR\rech_probe.c"
    Delete "$PLUGINSDIR\rech_probe.exe"

    ${If} $0 == "0"
        StrCpy $PROBE_RESULT "1"
    ${Else}
        StrCpy $PROBE_RESULT "0"
    ${EndIf}
FunctionEnd

Section "Install"
    ; Установка без линейки (%LOCALAPPDATA%\Rech\bin) - удаляется; её
    ; запись в PATH убирает общая чистка PATH ниже.
    ${If} ${FileExists} "$LOCALAPPDATA\Rech\bin\rech.exe"
        RMDir /r "$LOCALAPPDATA\Rech\bin"
    ${EndIf}

    SetOutPath "$INSTDIR"
    File "rech.exe"
    File "rech-file.ico"
    ; Boehm GC и OpenSSL под MinGW (fetch_deps.sh) - rech находит их сам,
    ; относительно rech.exe.
    RMDir /r "$INSTDIR\deps"
    SetOutPath "$INSTDIR\deps"
    File /r "deps\*.*"
    SetOutPath "$INSTDIR"
    WriteUninstaller "$INSTDIR\uninstall.exe"

    CreateDirectory "${SHIMS_DIR}"
    FileOpen $0 "${SHIMS_DIR}\rech${RECH_LINE}.cmd" w
    FileWrite $0 '@"$INSTDIR\rech.exe" %*$\r$\n'
    FileClose $0

    ; Значок Проводника для .rech/.rechproj/.rechi - ЗАГЛУШКА (не финальный
    ; дизайн, см. rech-vscode/icons - тот же файл там уже подключён как
    ; значок языка в самом VS Code). HKCU\Software\Classes (не HKCR/HKLM) -
    ; тот же принцип, что и весь установщик (RequestExecutionLevel user,
    ; без admin) - ассоциация видна только текущему пользователю. Один
    ; общий ProgID на все три расширения - им нечего различать НА УРОВНЕ
    ; иконки/ассоциации сейчас (открываются одним и тем же редактором),
    ; заводить три идентичных ProgID незачем.
    WriteRegStr HKCU "Software\Classes\.rech" "" "Rech.SourceFile"
    WriteRegStr HKCU "Software\Classes\.rechproj" "" "Rech.SourceFile"
    WriteRegStr HKCU "Software\Classes\.rechi" "" "Rech.SourceFile"
    WriteRegStr HKCU "Software\Classes\Rech.SourceFile" "" "Файл Rech"
    WriteRegStr HKCU "Software\Classes\Rech.SourceFile\DefaultIcon" "" "$INSTDIR\rech-file.ico,0"
    System::Call 'shell32::SHChangeNotify(i 0x08000000, i 0x0000, i 0, i 0)'

    ; Часовые пояса вшиты в rech.exe и в каждую собранную программу -
    ; каталог zoneinfo прежних версий установщика больше не нужен.
    RMDir /r "$INSTDIR\zoneinfo"

    WriteRegStr HKCU "${UNINST_KEY}" "DisplayName" "Rech ${RECH_LINE}"
    WriteRegStr HKCU "${UNINST_KEY}" "DisplayVersion" "${RECH_VERSION}"
    WriteRegStr HKCU "${UNINST_KEY}" "Publisher" "Rech"
    WriteRegStr HKCU "${UNINST_KEY}" "InstallLocation" "$INSTDIR"
    WriteRegStr HKCU "${UNINST_KEY}" "DisplayIcon" "$INSTDIR\rech-file.ico"
    WriteRegStr HKCU "${UNINST_KEY}" "UninstallString" '"$INSTDIR\uninstall.exe"'
    WriteRegDWORD HKCU "${UNINST_KEY}" "NoModify" 1
    WriteRegDWORD HKCU "${UNINST_KEY}" "NoRepair" 1

    ; PATH: убрать все каталоги Rech (другие линейки, shims, установку без
    ; линейки), добавить свой и shims - rech в терминале = эта линейка.
    ReadRegStr $1 HKCU "Environment" "Path"
    !insertmacro PathFitsCheck
    ${If} $0 == "1"
        Push $1
        Push "$LOCALAPPDATA\Rech\"
        Call PathWithout
        Pop $1
        ${If} $1 == ""
            StrCpy $1 "$INSTDIR;${SHIMS_DIR}"
        ${Else}
            StrCpy $1 "$1;$INSTDIR;${SHIMS_DIR}"
        ${EndIf}
        WriteRegExpandStr HKCU "Environment" "Path" $1
        SendMessage ${HWND_BROADCAST} ${WM_WININICHANGE} 0 "STR:Environment" /TIMEOUT=5000
    ${Else}
        MessageBox MB_OK|MB_ICONEXCLAMATION "Переменная PATH слишком длинная, установщик её не менял.$\r$\n$\r$\nДобавьте в PATH вручную:$\r$\n  $INSTDIR$\r$\n  ${SHIMS_DIR}$\r$\nи уберите оттуда другие каталоги %LOCALAPPDATA%\Rech\."
    ${EndIf}

    ; Компилятор - тот же порядок поиска, что и internal/toolchain.CC (env
    ; $CC не проверяется тут отдельно - установщик работает от имени
    ; пользователя ДО того, как тот запустит rech, переменная $CC - его
    ; личный выбор на будущее, не влияет на probe здесь): cc, затем gcc,
    ; затем clang. $CCTOOL несёт имя сработавшего - используется ДАЛЬШЕ
    ; для проб всех остальных библиотек, "" - ни один не найден, все пробы
    ; библиотек ниже тогда пропускаются целиком (без компилятора проверить
    ; линковку нечем, тот же принцип, что "if [ -n "$CC_BIN" ]" в
    ; install.sh).
    StrCpy $CCTOOL "cc"
    nsExec::ExecToStack 'where $CCTOOL'
    Pop $2
    ${If} $2 != "0"
        StrCpy $CCTOOL "gcc"
        nsExec::ExecToStack 'where $CCTOOL'
        Pop $2
        ${If} $2 != "0"
            StrCpy $CCTOOL "clang"
            nsExec::ExecToStack 'where $CCTOOL'
            Pop $2
        ${EndIf}
    ${EndIf}
    ${If} $2 != "0"
        StrCpy $CCTOOL ""
        MessageBox MB_OK|MB_ICONEXCLAMATION "Не найден C-компилятор (cc/gcc/clang) в PATH.$\r$\n$\r$\nRech транспилирует программы в C и требует системный компилятор для финальной сборки (rech build/rech run). Установите MinGW-w64, например:$\r$\n  winget install BrechtSanders.WinLibs.POSIX.UCRT$\r$\nи добавьте его bin-каталог в PATH."
    ${EndIf}

    ${If} $CCTOOL != ""
        StrCpy $MISSING_HINTS ""

        ; Boehm GC и OpenSSL не проверяются - они в комплекте (deps).

        ; Клиентские библиотеки БД - тем же принципом, что install.sh
        ; (cbackend не включает их настоящие заголовки - internal/backend/
        ; cbackend/db.go, - проба без #include, только линковка по имени).
        StrCpy $PROBE_HEADERS ""
        StrCpy $PROBE_LIBFLAGS "-lsqlite3"
        Call ProbeLib
        ${If} $PROBE_RESULT == "0"
            StrCpy $MISSING_HINTS "$MISSING_HINTS$\r$\n  - SQLite ($\"БД$\" со схемой sqlite:): vcpkg install sqlite3"
        ${EndIf}

        StrCpy $PROBE_LIBFLAGS "-lpq"
        Call ProbeLib
        ${If} $PROBE_RESULT == "0"
            StrCpy $MISSING_HINTS "$MISSING_HINTS$\r$\n  - PostgreSQL ($\"БД$\" со схемой postgres://): vcpkg install libpq (или libpq.lib из поставки PostgreSQL)"
        ${EndIf}

        StrCpy $PROBE_LIBFLAGS "-lmysqlclient"
        Call ProbeLib
        ${If} $PROBE_RESULT == "0"
            StrCpy $MISSING_HINTS "$MISSING_HINTS$\r$\n  - MySQL ($\"БД$\" со схемой mysql://): vcpkg install libmysql (или MySQL Connector/C)"
        ${EndIf}

        ; nghttp2/libpng/libjpeg - cbackend ДЕЙСТВИТЕЛЬНО включает
        ; настоящие заголовки этих библиотек, проба честно #include их же
        ; (тот же принцип, что новый блок install.sh).
        StrCpy $PROBE_HEADERS "nghttp2/nghttp2.h"
        StrCpy $PROBE_LIBFLAGS "-lnghttp2"
        Call ProbeLib
        ${If} $PROBE_RESULT == "0"
            StrCpy $MISSING_HINTS "$MISSING_HINTS$\r$\n  - nghttp2 (HTTP/2- и gRPC-функции, $\"http2_*$\"/$\"grpc_*$\"/$\"слушать_grpcs$\"): vcpkg install nghttp2 (или MSYS2: pacman -S mingw-w64-x86_64-libnghttp2)"
        ${EndIf}

        StrCpy $PROBE_HEADERS "png.h"
        StrCpy $PROBE_LIBFLAGS "-lpng"
        Call ProbeLib
        ${If} $PROBE_RESULT == "0"
            StrCpy $MISSING_HINTS "$MISSING_HINTS$\r$\n  - libpng ($\"декодировать_изображение$\"/$\"закодировать_изображение$\" с ФорматИзображения.PNG): vcpkg install libpng"
        ${EndIf}

        ; jpeglib.h требует "stdio.h" ДО себя (FILE) - отдельная функция
        ; (ProbeLibTwoHeaders), см. её package doc выше.
        StrCpy $PROBE_HEADERS "jpeglib.h"
        StrCpy $PROBE_LIBFLAGS "-ljpeg"
        Call ProbeLibTwoHeaders
        ${If} $PROBE_RESULT == "0"
            StrCpy $MISSING_HINTS "$MISSING_HINTS$\r$\n  - libjpeg ($\"декодировать_изображение$\"/$\"закодировать_изображение$\" с ФорматИзображения.JPEG): vcpkg install libjpeg-turbo (или MSYS2: pacman -S mingw-w64-x86_64-libjpeg-turbo)"
        ${EndIf}

        ${If} $MISSING_HINTS != ""
            MessageBox MB_OK|MB_ICONINFORMATION "Rech установлен, но не все ОПЦИОНАЛЬНЫЕ библиотеки для сборки Rech-программ найдены (нужны только программе, реально использующей соответствующую фичу):$\r$\n$MISSING_HINTS"
        ${EndIf}
    ${EndIf}
SectionEnd

Section "Uninstall"
    ; Значок файлов .rech убирается, только если он от этой линейки.
    ReadRegStr $0 HKCU "Software\Classes\Rech.SourceFile\DefaultIcon" ""
    ${If} $0 == "$INSTDIR\rech-file.ico,0"
        DeleteRegKey HKCU "Software\Classes\.rech"
        DeleteRegKey HKCU "Software\Classes\.rechproj"
        DeleteRegKey HKCU "Software\Classes\.rechi"
        DeleteRegKey HKCU "Software\Classes\Rech.SourceFile"
        System::Call 'shell32::SHChangeNotify(i 0x08000000, i 0x0000, i 0, i 0)'
    ${EndIf}

    Delete "$INSTDIR\rech.exe"
    Delete "$INSTDIR\rech-file.ico"
    Delete "$INSTDIR\uninstall.exe"
    ; Каталог zoneinfo прежних версий установщика.
    RMDir /r "$INSTDIR\zoneinfo"
    RMDir /r "$INSTDIR\deps"
    RMDir "$INSTDIR"
    ; Каталог линейки - только если опустел.
    RMDir "$INSTDIR\.."

    DeleteRegKey HKCU "${UNINST_KEY}"

    Delete "${SHIMS_DIR}\rech${RECH_LINE}.cmd"
    RMDir "${SHIMS_DIR}"

    ReadRegStr $1 HKCU "Environment" "Path"
    !insertmacro PathFitsCheck
    ${If} $0 == "1"
        Push $1
        Push "$INSTDIR\"
        Call un.PathWithout
        Pop $1
        ${IfNot} ${FileExists} "${SHIMS_DIR}\*.*"
            Push $1
            Push "${SHIMS_DIR}\"
            Call un.PathWithout
            Pop $1
        ${EndIf}
        WriteRegExpandStr HKCU "Environment" "Path" $1
        SendMessage ${HWND_BROADCAST} ${WM_WININICHANGE} 0 "STR:Environment" /TIMEOUT=5000
    ${EndIf}
    RMDir "$LOCALAPPDATA\Rech"
SectionEnd
