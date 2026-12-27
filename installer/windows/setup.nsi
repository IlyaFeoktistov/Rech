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
; C-компилятор не устанавливает (Rech транспилирует в C и собирает
; программы системным компилятором, см. README.md, "Зависимости для
; сборки") - только проверяет его наличие и предупреждает; установка не
; прерывается ни при каких предупреждениях.
;
; Собрать: положить rech.exe (go build -o rech.exe ./cmd/rech, GOOS=windows)
; рядом с этим файлом, затем "makensis setup.nsi" - см. build.ps1.
;
; PATH длиннее, чем помещается в строку NSIS (NSIS_MAX_STRLEN), не
; изменяется вовсе - иначе записался бы обрезанным; установщик просит
; добавить каталог вручную.
;
; Статические библиотеки идут в комплекте (deps рядом с rech.exe, состав -
; в fetch_deps.sh): Boehm GC, OpenSSL, SQLite, libpq, nghttp2, zlib, libpng,
; libjpeg-turbo. Вне комплекта только клиент MySQL - его наличие проверяется
; пробной линковкой найденным компилятором ($CCTOOL), как в
; installer/unix/install.sh; если не нашёлся - короткое сообщение, как его
; поставить.

!include "LogicLib.nsh"

; Name/OutFile/Unicode/SetCompressor - директивы заголовка NSIS, идут до
; любых Var/Function/Section: иначе makensis фиксирует заголовок раньше и
; падает с "Can't change target architecture after data already got
; compressed or header already changed!".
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

Var CCTOOL         ; имя сработавшего компилятора (cc/gcc/clang) или "" - не найден
Var PROBE_LIBFLAGS ; флаги линковщика очередной пробы, например "-lmysqlclient"
Var PROBE_RESULT   ; "1" - найдена, "0" - не найдена, заполняется ProbeLib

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

; ProbeLib - компилирует и линкует "$PLUGINSDIR\rech_probe.c" (пустой
; main) через $CCTOOL с флагами $PROBE_LIBFLAGS; ненулевой код возврата -
; библиотеку линковщик не нашёл. Результат - $PROBE_RESULT ("1"/"0").
; $PLUGINSDIR - временный каталог установщика, NSIS удаляет его сам.
Function ProbeLib
    FileOpen $0 "$PLUGINSDIR\rech_probe.c" w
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
    ; Статические библиотеки под MinGW (fetch_deps.sh) - rech находит их
    ; сам, относительно rech.exe.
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

    ; Компилятор ищется в том же порядке, что internal/toolchain.CC: cc,
    ; затем gcc, затем clang ($CC здесь не учитывается). Без компилятора
    ; проверить линковку библиотек нечем - проба MySQL пропускается.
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
        MessageBox MB_OK|MB_ICONINFORMATION "Rech установлен. Для сборки программ нужен C-компилятор (cc, gcc или clang) в PATH, например MinGW-w64:$\r$\n  winget install BrechtSanders.WinLibs.POSIX.UCRT"
    ${EndIf}

    ; Клиент MySQL - единственная библиотека вне комплекта (deps).
    ${If} $CCTOOL != ""
        StrCpy $PROBE_LIBFLAGS "-lmysqlclient"
        Call ProbeLib
        ${If} $PROBE_RESULT == "0"
            MessageBox MB_OK|MB_ICONINFORMATION "Rech установлен. Для работы с MySQL нужна библиотека libmysqlclient:$\r$\n  vcpkg install libmysql"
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
