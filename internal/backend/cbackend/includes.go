package cbackend

import (
	"fmt"
	"strings"

	"github.com/IlyaFeoktistov/Rech/internal/ir"
)

// writeIncludes - начало C-файла: шапка, макросы, которые обязаны стоять до
// системных заголовков, и сами #include - по флагам uses*, уже взведённым
// генерацией тел функций.
func writeIncludes(sb *strings.Builder, ctx *irGenCtx, prog *ir.Program) {
	sb.WriteString("// Автоматически сгенерировано компилятором rech. Не редактировать руками.\n")
	if ctx.usesProcMem {
		// _GNU_SOURCE - ДО любого системного заголовка (glibc проверяет
		// её при первом же include) - process_vm_readv/process_vm_writev
		// (procmem.go) объявлены в <sys/uio.h> только при этом
		// определении (man process_vm_readv(2), "Feature Test Macro
		// Requirements").
		sb.WriteString("#ifdef __linux__\n#define _GNU_SOURCE\n#endif\n")
	}
	if ctx.usesRandom {
		// _CRT_RAND_S должен быть определён ДО ЛЮБОГО системного заголовка,
		// не только до собственного "#include <stdlib.h>" ниже - на
		// MinGW-w64 "#include <windows.h>" (эмитится безусловно на Windows,
		// см. ниже) транзитивно тянет <stdlib.h> сам, раньше, чем эта
		// программа успела бы дойти до своего явного include - объявление
		// rand_s (crypto.RandomHelpers) тогда пропадает молча (заголовочный
		// guard <stdlib.h> уже сработал БЕЗ макроса), и gcc падает с
		// "implicit declaration of function 'rand_s'" - найдено живым
		// прогоном на настоящем MinGW-w64 (не воспроизводится на MSVC,
		// который либо не имеет такого транзитивного пути, либо переживает
		// повторное включение иначе).
		sb.WriteString("#ifdef _WIN32\n#define _CRT_RAND_S\n#endif\n")
	}
	sb.WriteString("#include <stdio.h>\n")
	sb.WriteString("#include <stdbool.h>\n")
	sb.WriteString("#include <stdint.h>\n")
	sb.WriteString(decimalTypedef)
	if ctx.usesStateFlags {
		sb.WriteString("#include <stddef.h>\n")
	}
	// windows.h/shellapi.h - rech_init_console/rech_init_args нужны
	// безусловно, файловый ввод-вывод - за MultiByteToWideChar.
	// WIN32_LEAN_AND_MEAN/winsock2.h - нужны при usesSockets. ДО "#include
	// <gc.h>" ниже - на Windows редирект CreateThread -> GC_CreateThread
	// внутри <gc.h> (потоки, см. ensureTaskWrapper) активен только если сам
	// <gc.h> уже видит, что windows.h включён.
	sb.WriteString("#ifdef _WIN32\n#define WIN32_LEAN_AND_MEAN\n#include <windows.h>\n#include <shellapi.h>\n#endif\n")
	// "сборка.заголовки" файла проекта (ctx.externHeaders) - подключены как
	// есть, доверием пользователя (см. package doc extern_headers.go) -
	// делает настоящий прототип видимым для ЛЮБОЙ "внешняя функция"/
	// "внешняя структура" программы, не только курируемого списка ниже.
	for _, h := range ctx.externHeaders {
		fmt.Fprintf(sb, "#include <%s>\n", h)
	}
	// gc.h - Boehm GC (сущность/класс - ссылочная семантика, выделяются
	// GC_MALLOC, см. generateIREntityCtor) - только если в
	// программе реально есть хотя бы одна ссылочная сущность (ctx.usesGC) -
	// в отличие от -lm/остальных всегда-подключаемых заголовков, libgc не
	// входит в стандартный C-тулчейн ни на одной платформе (проверено
	// эмпирически - ни на Ubuntu, ни на MinGW-w64 её нет по умолчанию),
	// программа без единой сущности не должна требовать её установки.
	// internal/toolchain.CC ищет ровно эту строку в файле, чтобы решить,
	// нужен ли "-lgc" при линковке.
	// GC_THREADS - открывает интерцепцию pthread_create/CreateThread
	// (gc_pthread_redirects.h/win32-редирект внутри <gc.h> сам подменяет их
	// на GC_pthread_create/GC_CreateThread, регистрирующие поток в GC
	// автоматически, см. ensureTaskWrapper) - должен идти ДО "#include
	// <gc.h>" (заголовочный guard <gc.h> учитывает его только на первое
	// включение).
	if ctx.usesThreads || ctx.usesHTTP2 {
		sb.WriteString("#define GC_THREADS\n")
	}
	if ctx.usesGC || ctx.usesThreads || ctx.usesHTTP2 || ctx.usesCoroutines || ctx.usesSockets {
		sb.WriteString("#include <gc.h>\n")
	}
	if ctx.includesStringH {
		sb.WriteString("#include <string.h>\n")
	}
	if ctx.includesStdlibH {
		sb.WriteString("#include <stdlib.h>\n")
	}
	// <regex.h>/<locale.h> - "регулярное" (rech_regex_find_all, regex.go) -
	// POSIX regcomp/regexec/regfree + setlocale (кириллица в "\w"/классах
	// символов, см. package doc regexHelpers). Windows/MinGW не гарантирует
	// POSIX regex.h из коробки (в отличие от glibc) - тот же класс
	// ограничения переносимости, что уже принят у "Блокировка"/потоков
	// (ctx.usesThreads, POSIX-only ветка ниже) - не решён здесь, зафиксирован
	// как известное ограничение.
	if ctx.usesRegex {
		sb.WriteString("#include <regex.h>\n#include <locale.h>\n")
	}
	if ctx.includesMathH {
		sb.WriteString("#include <math.h>\n")
	}
	if ctx.usesDateTime || ctx.usesSleep {
		sb.WriteString("#include <time.h>\n")
	}
	if ctx.usesExceptions {
		sb.WriteString("#include <setjmp.h>\n")
	}
	if ctx.usesConsole {
		// termios.h/sys/ioctl.h/unistd.h - "установить_сырой_режим"/
		// "ширина_терминала"/"высота_терминала" (console.go) - на Windows не
		// нужны вовсе (windows.h уже подключён безусловно выше, консольный
		// API - оттуда же).
		sb.WriteString("#ifndef _WIN32\n#include <termios.h>\n#include <sys/ioctl.h>\n#include <unistd.h>\n#endif\n")
	}
	if ctx.usesShutdownFlag || ctx.usesSockets || ctx.usesSignals {
		// usesSockets - "signal(SIGPIPE, SIG_IGN)" (см. package doc
		// socketTypeAndConnectCode) - без него запись в уже закрытый
		// пиром сокет убивает ВЕСЬ процесс (POSIX-умолчание для SIGPIPE -
		// завершение, не просто ошибка `write`/`send`).
		sb.WriteString("#include <signal.h>\n")
	}
	if ctx.usesSignals {
		// <unistd.h> - только POSIX-ветка "rech_send_signal" (signals.go,
		// "отправить_сигнал"): kill()/pid_t объявлены там же, что и у
		// остальных POSIX-специфичных вызовов процесса в этом компиляторе -
		// на Windows не нужен, там используются GenerateConsoleCtrlEvent/
		// TerminateProcess из уже подключённого <windows.h>.
		sb.WriteString("#ifndef _WIN32\n#include <unistd.h>\n#endif\n")
	}
	if ctx.usesNonBlockingRead {
		// <poll.h> - POSIX poll() (nonblocking_read.go, "можно_прочитать_байт").
		// <io.h> - Windows _fileno/_get_osfhandle (windows.h уже подключён
		// безусловно выше, WaitForSingleObject - оттуда же).
		sb.WriteString("#ifndef _WIN32\n#include <poll.h>\n#else\n#include <io.h>\n#endif\n")
	}
	if ctx.usesKeyboard {
		// <linux/input.h> - struct input_event/EV_KEY/KEY_*/EVIOCGBIT
		// (runtime/keyboard, "прочитать_код_клавиши"). <dirent.h>/<fcntl.h> -
		// перебор /dev/input/event* (opendir/readdir) и open() устройства.
		// <poll.h>/<time.h> - тот же неблокирующий опрос с дедлайном, что и
		// у usesNonBlockingRead выше, плюс clock_gettime(CLOCK_MONOTONIC)
		// для многошагового таймаута (несколько событий подряд могут не
		// быть клавишей). <string.h> - memset/strncmp/snprintf. На Windows
		// ничего из этого не нужно - ReadConsoleInputW уже объявлен через
		// windows.h, подключённый безусловно выше.
		sb.WriteString("#ifndef _WIN32\n#include <linux/input.h>\n#include <dirent.h>\n#include <fcntl.h>\n#include <poll.h>\n#include <time.h>\n#include <string.h>\n#include <unistd.h>\n#endif\n")
	}
	if ctx.usesCwd {
		// <unistd.h> - POSIX getcwd() (runtime/process/cwd.go, "текущий_
		// каталог"). На Windows не нужен - GetCurrentDirectoryW уже
		// объявлена через windows.h, подключённый безусловно выше.
		sb.WriteString("#ifndef _WIN32\n#include <unistd.h>\n#endif\n")
	}
	if ctx.usesSubprocess {
		// <unistd.h> - fork/execvp/pipe/dup2/chdir/_exit. <sys/wait.h> -
		// waitpid/WIFEXITED/WEXITSTATUS/WIFSIGNALED/WTERMSIG. <fcntl.h> -
		// F_SETFD/FD_CLOEXEC (самопайп, см. package doc subprocess.go).
		// <errno.h> - errno в потомке после неудачного execvp. <poll.h> -
		// как и usesNonBlockingRead, но независимо от него (программа может
		// вызвать "выполнить_команду" без единого "можно_прочитать_байт").
		// На Windows ничего из этого не нужно - CreateProcessA/CreatePipe/
		// CreateThread уже объявлены через windows.h, подключённый
		// безусловно выше.
		sb.WriteString("#ifndef _WIN32\n#include <unistd.h>\n#include <sys/wait.h>\n#include <fcntl.h>\n#include <errno.h>\n#include <poll.h>\n#endif\n")
	}
	if ctx.usesProcMem {
		// <sys/ptrace.h> - ptrace(PTRACE_ATTACH/PTRACE_DETACH). <sys/uio.h> -
		// process_vm_readv/process_vm_writev + struct iovec. <sys/wait.h> -
		// waitpid, сразу после PTRACE_ATTACH (см. package doc procmem.go).
		// Именно "__linux__", не "#ifndef _WIN32" - обе функции
		// process_vm_readv/writev - расширения Linux, на macOS их нет.
		// На Windows ничего из этого не нужно - OpenProcess/
		// ReadProcessMemory/WriteProcessMemory уже объявлены через
		// windows.h, подключённый безусловно выше.
		sb.WriteString("#ifdef __linux__\n#include <sys/ptrace.h>\n#include <sys/uio.h>\n#include <sys/wait.h>\n#include <sys/types.h>\n#include <unistd.h>\n#endif\n")
	}
	if ctx.usesProcRegs {
		// <sys/user.h> - struct user_regs_struct (PTRACE_GETREGS/SETREGS,
		// procregs.go) - Linux-специфичный заголовок (тот же принцип, что
		// и usesProcMem выше). На Windows не нужен - CONTEXT уже объявлена
		// через windows.h.
		sb.WriteString("#ifdef __linux__\n#include <sys/user.h>\n#endif\n")
	}
	if ctx.usesSockets {
		// <errno.h> - только POSIX-ветка: "принять"/"установить_таймаут"
		// различают "истёк таймаут" (EAGAIN/EWOULDBLOCK) от настоящей
		// ошибки accept() - на Windows та же проверка идёт через
		// WSAGetLastError()/WSAETIMEDOUT (winsock2.h), errno там не нужен.
		// <fcntl.h> - "принять" на корутине (plainSocketOpsCode)
		// временно переводит слушающий сокет в неблокирующий режим
		// (fcntl/F_GETFL/F_SETFL/O_NONBLOCK) перед accept() - дубль с
		// ctx.usesSubprocess выше безвреден (обычный include guard).
		sb.WriteString("#ifdef _WIN32\n#include <winsock2.h>\n#include <ws2tcpip.h>\n#else\n#include <sys/socket.h>\n#include <netinet/in.h>\n#include <arpa/inet.h>\n#include <netdb.h>\n#include <unistd.h>\n#include <errno.h>\n#include <fcntl.h>\n#endif\n")
	}
	// <openssl/ssl.h>/<openssl/err.h> - TLS ("слушать_tcp_защищённо", docs/
	// tls.go) - единственная внешняя (не входящая в стандартный
	// C-тулчейн) библиотека этого блока, кроме libgc/клиентов БД выше -
	// НАСТОЯЩИЙ TLS-стек, не переиспользованная collection/панический
	// хелпер, поэтому не эмитится безусловно вместе с usesSockets - только
	// когда программа реально вызвала "слушать_tcp_защищённо" (-lssl
	// -lcrypto - internal/toolchain/cc.go, по маркеру этого #include).
	if ctx.usesTLS {
		sb.WriteString("#include <openssl/ssl.h>\n#include <openssl/err.h>\n")
	}
	// <openssl/evp.h>/<openssl/rand.h> - AES-256-GCM ("зашифровать"/
	// "расшифровать", aes.go) - тот же OpenSSL, что и у TLS выше, но
	// отдельный флаг/отдельный маркер для -lcrypto (internal/toolchain/
	// cc.go): "зашифровать"/"расшифровать" не тянут libssl (нет TLS-
	// рукопожатия), только libcrypto (EVP/RAND) - не одно и то же с usesTLS,
	// программа может использовать одно без другого.
	if ctx.usesAES {
		sb.WriteString("#include <openssl/evp.h>\n#include <openssl/rand.h>\n")
	}
	// <openssl/pem.h>/<openssl/bio.h> - асимметричная подпись
	// ("сгенерировать_приватный_ключ"/"получить_публичный_ключ"/
	// "подписать"/"проверить_подпись", signing.go) - <openssl/evp.h> тут же
	// (EVP_PKEY и т. п.), но не дублируется, если usesAES уже его подключил
	// - "-lcrypto" всё равно достаточно (проверка cc.go по любому из двух
	// маркеров - "#include <openssl/evp.h>" присутствует в обоих случаях).
	if ctx.usesSigning {
		if !ctx.usesAES {
			sb.WriteString("#include <openssl/evp.h>\n")
		}
		sb.WriteString("#include <openssl/pem.h>\n#include <openssl/bio.h>\n")
	}
	// <nghttp2/nghttp2.h> - HTTP/2-транспорт (http2.go) - единственная
	// внешняя библиотека этого блока, кроме OpenSSL выше (-lnghttp2,
	// internal/toolchain/cc.go, по маркеру этого #include) - POSIX-only
	// (см. package doc http2.go, "#error" на _WIN32 внутри самого рантайма),
	// поэтому <sys/time.h> (struct timeval, тайм-аут recv() у IO-потока)
	// подключается тут же, безусловно вместе с ним.
	if ctx.usesHTTP2 {
		sb.WriteString("#include <nghttp2/nghttp2.h>\n#include <sys/time.h>\n")
	}
	// <zlib.h> - gzip-(де)компрессия gRPC-сообщений (grpc.go,
	// rech_gzip_compress/rech_gzip_decompress) - безусловно вместе с gRPC
	// (ctx.usesGRPC), не отдельным опт-ином: "grpc_прочитать_сообщение"
	// обязана уметь распаковать входящее сжатое сообщение от НАСТОЯЩЕГО
	// gRPC-собеседника независимо от того, использует ли САМА программа
	// "grpc_отправить_сообщение_сжато" (-lz, internal/toolchain/cc.go, по
	// маркеру этого #include).
	if ctx.usesGRPC {
		sb.WriteString("#include <zlib.h>\n")
	}
	// <png.h>/<jpeglib.h>/<setjmp.h> - PNG/JPEG-кодек (png.go/jpeg.go/
	// imagecodec.go, "декодировать_изображение"/"закодировать_изображение")
	// - libpng+libjpeg, обе разом (-lpng -ljpeg - internal/toolchain/cc.go,
	// по маркерам этих #include) - третий срез работы с изображениями
	// ("Работа с изображениями"); <stdio.h> (FILE) уже
	// подключён безусловно выше - <jpeglib.h> сам его требует, но не
	// включает. setjmp/longjmp - собственный обработчик ошибок libjpeg
	// (package doc jpeg.go), НЕ через ctx.usesExceptions (тот подключается
	// только при "попытаться"/"поймать" в самой Rech-программе, независимая
	// причина).
	if ctx.usesImageCodec {
		sb.WriteString("#include <png.h>\n#include <jpeglib.h>\n#include <setjmp.h>\n")
	}
	// Потоки ("запустить"/"дождаться") и "Блокировка" - на Windows
	// CreateThread/CRITICAL_SECTION уже объявлены через windows.h выше,
	// отдельного заголовка не нужно; на POSIX - pthread.h (pthread_mutex_t
	// оттуда же, что и pthread_create - один и тот же заголовок для обоих
	// usesThreads/usesMutex, поэтому один общий #include, не два одинаковых).
	// usesTLS/prog.UsesDB - тоже pthread_mutex_t (реестр TLS-соединений,
	// tls.go, rech_tls_lock; общий мьютекс rech_db_t, db.go) - их
	// собственная блокировка нужна независимо от того, использует ли
	// ПРОГРАММА "запустить"/"Блокировка" - "БД" может быть полем сущности
	// или параметром функции, разделяемым между потоками, запущенными где
	// угодно в программе - её собственная блокировка защищает ЭТО
	// соединение, независимо от того, как именно программа организует
	// свою многопоточность.
	if ctx.usesThreads || ctx.usesMutex || ctx.usesSemaphore || ctx.usesTLS || prog.UsesDB || ctx.usesActiveTaskWait || ctx.usesOptions {
		sb.WriteString("#ifndef _WIN32\n#include <pthread.h>\n#endif\n")
	}
	sb.WriteString("\n")
}
