package cbackend

import (
	"fmt"
	"strings"

	"github.com/IlyaFeoktistov/Rech/internal/rtmsg"
)

// builtinFlags - какие runtime-хелперы понадобились из-за вызова встроенных
// функций (internal/builtins, шаг 8) - единственная таблица диспетчеризации
// (builtinCallCode) на весь backend, чтобы её не пришлось поддерживать
// отдельно на каждый путь кодогенерации.
type builtinFlags struct {
	// usesStrCmp - нужен ли strcmp (встроенная "содержит" - strstr тоже из
	// string.h, тот же заголовок; сравнение Строка "=="/"!=" вне builtin'ов
	// само по себе также использует этот флаг - тот же заголовок нужен по
	// той же причине).
	usesStrCmp bool
	// usesPanic - нужен ли rech_panic (helper аварийного завершения
	// процесса): встроенные generic-коллекции (выход за границы/операция на
	// пустой коллекции, шаг 4.2), "утверждать" (ложное условие),
	// целочисленное деление на ноль и большинство встроенных функций шага 8
	// (неверный формат ввода, ошибка открытия/чтения файла, индекс
	// аргумента вне диапазона) - все случаи используют один и тот же
	// helper.
	usesPanic bool
	// usesMath - нужен ли <math.h> (встроенные функции шага 8: корень,
	// степень, округлить, потолок, пол, модуль).
	usesMath bool
	// usesIntSign - нужен ли rech_sign (встроенная функция "знак") -
	// отдельный от usesMath флаг: сама функция - три сравнения, не вызов
	// <math.h> (copysign даёт только знак БЕЗ различения нуля от
	// положительного, здесь нужны все три исхода -1/0/1).
	usesIntSign bool
	// usesIntMinMax - нужен ли rech_min_int/rech_max_int (встроенные функции
	// "наименьшее"/"наибольшее") - отдельные от "минимум"/"максимум" (те -
	// fmin/fmax из <math.h> над Действительное) целочисленные версии: у
	// Действительное 53-битная mantissa, "наименьшее"/"наибольшее" не теряют
	// точность у Целое за её пределами.
	usesIntMinMax bool
	// usesClamp - нужен ли rech_clamp (встроенная функция "ограничить").
	usesClamp bool
	// usesIntPow - нужен ли rech_int_pow (встроенная функция
	// "степень_целого") - см. package doc intPow (internal/interp/
	// builtins.go) той же семантики (exp < 0 - 0).
	usesIntPow bool
	// usesRandom - нужны ли rech_random/rech_random_int (встроенные функции
	// "случайное"/"случайное_целое", random.go) - arc4random/
	// arc4random_uniform из <stdlib.h> (glibc >= 2.36, BSD/macOS - без
	// ручного rand()/srand()), не math/rand-аналог: криптографически
	// стойкий источник нужен в первую очередь для токенов сессий (см.
	// examples/проекты/http_сервер).
	usesRandom bool
	// usesStringOps - нужны ли rech_string_length/rech_substring/
	// rech_string_find (встроенные функции "длина_строки"/"подстрока"/
	// "позиция_в_строке", string_ops.go) - индексация по code point'ам
	// Unicode, не байтам.
	usesStringOps bool
	// usesStringText - регистр/замена/префикс/суффикс (strutil.TextHelpers).
	usesStringText bool
	// usesConsoleInput - нужны ли rech_read_line/rech_read_int/
	// rech_read_float (встроенные функции шага 8: прочитать_строку,
	// прочитать_целое, прочитать_число) - все три хелпера эмитятся вместе,
	// если использован хоть один (rech_read_int/rech_read_float построены
	// поверх rech_read_line). Подразумевает usesPanic (некорректный формат
	// ввода/конец ввода - тот же rech_panic, что и везде).
	usesConsoleInput bool
	// usesFileIO - нужны ли rech_open*/rech_read/rech_write/rech_close/
	// rech_read_line_from_file (встроенные функции шага 8: открыть*/
	// прочитать/записать/закрыть, "для X в Файл") - платформенно-ветвящийся
	// helper только в самом открытии файла (fopen против _wfopen), в
	// отличие от usesConsoleInput/usesMath - те везде используют один и тот
	// же стандартный C. Подразумевает usesPanic (ошибка открытия/чтения -
	// тот же rech_panic).
	usesFileIO bool
	// usesCurrentOS - нужен ли rech_current_os (встроенная функция
	// "текущая_ос") - см. currentOSHelper.
	usesCurrentOS bool
	// usesSockets - нужны ли rech_listen_tcp/rech_accept/rech_connect_tcp/
	// rech_connect_udp/rech_send/rech_recv/rech_close_socket (встроенные
	// функции шага 8: слушать_tcp/принять/подключиться_tcp/
	// подключиться_udp/отправить/получить/закрыть_сокет) - платформенно-
	// ветвящийся helper (BSD-сокеты против Winsock), плюс -lws2_32 на
	// Windows (internal/toolchain). Подразумевает usesPanic.
	usesSockets bool
	// usesUDPDatagram - нужны ли rech_recv_from/rech_send_to (встроенные
	// функции "получить_от"/"отправить_в", udp.go) - recvfrom/sendto над
	// udp-узлом, полученным "сетевой_узел" БЕЗ хоста - подразумевает
	// usesSockets (те же заголовки/rech_socket_t) и rechDupHelper
	// (rech_recv_from копирует адрес отправителя через rech_dup).
	usesUDPDatagram bool
	// usesHTTP - нужен ли rech_http_request/rech_recv_until_close/rech_dup
	// (встроенная функция шага 9: "запрос", HTTP-клиент типа curl) - строит
	// HTTP/1.1-запрос и парсит ответ поверх уже существующих rech_connect_tcp/
	// rech_send из socketHelpers, поэтому подразумевает usesSockets (и
	// usesPanic - через них).
	usesHTTP bool
	// usesHTTPStream - "запрос_потоком" (http_stream.go), подразумевает usesHTTP.
	usesHTTPStream bool
	// usesWebSocket - функции WebSocket (runtime/websocket): сокеты с TLS,
	// rech_header_value, Список<Байт>.
	usesWebSocket bool
	// usesTimeUnits - "время(единица)" (rech_time_now_in, time_unit.go).
	usesTimeUnits bool
	// usesHTTPServer - нужен ли rech_http_accept_request/rech_http_send_response
	// (встроенные функции "принять_http"/"отправить_http_ответ" - минимальный
	// HTTP-сервер поверх уже существующих сетевых примитивов, см.
	// httpServerHelpers) - подразумевает usesSockets.
	usesHTTPServer bool
	// usesQueryParams - нужен ли rech_query_params (встроенная функция
	// "параметры_пути" - разбор query-строки в Словарь<Строка, Строка>, см.
	// httpserver.go, queryParamsHelper).
	usesQueryParams bool
	// usesBytesIO - нужны ли rech_read_bytes/rech_write_bytes/
	// rech_read_whole_file_bytes/rech_write_file_bytes (internal/semantic/
	// bytesio.go, "Список<Байт>"-варианты файлового ввода-вывода) -
	// подразумевает usesFileIO (те же rech_file_t/rech_open_mode) и
	// usesByteListWrap (rech_bytes_wrap).
	usesBytesIO bool
	// usesByteListWrap - нужна ли rech_bytes_wrap (bytesio.go,
	// bytesWrapHelper) - и usesBytesIO (файловый ввод-вывод), и
	// usesHTTPBytes (сетевой, httpbytes.go) нуждаются в ней независимо
	// друг от друга, поэтому отдельный флаг, не завязанный ни на один из
	// них конкретно.
	usesByteListWrap bool
	// usesHTTPBytes - нужны ли rech_http_accept_request_bytes/
	// rech_http_send_response_bytes (internal/semantic/httpbytes.go,
	// "принять_http_байты"/"отправить_http_ответ_байты") - подразумевает
	// usesHTTPServer (тот же rech_recv_http_request/rech_http_parse_head,
	// httpserver.go) и usesByteListWrap.
	usesHTTPBytes bool
	// usesByteStringConv - нужны ли rech_string_from_bytes/rech_bytes_
	// from_string (internal/semantic/bytesio.go, "строка_из_байт"/"байты_
	// из_строки") - подразумевает usesByteListWrap (rech_bytes_wrap), но
	// не usesBytesIO/usesHTTPBytes (не нужны ни rech_file_t, ни сокеты).
	usesByteStringConv bool
	// usesMultipart - нужен ли rech_parse_multipart (internal/semantic/
	// multipart.go, "разобрать_multipart") - подразумевает usesByteListWrap
	// (rech_bytes_wrap) и rech_dup (см. её условие ниже).
	usesMultipart bool
	// usesDateTime - нужны ли rech_time_now/rech_time_to_date/
	// rech_date_to_time/rech_date_to_string (datetime.go) - встроенные
	// функции "время"/"время_как_дата"/"дата_как_время"/"дату_в_строку".
	usesDateTime bool
	// usesDateParse - нужен ли rech_parse_date (dateparse.go) - встроенная
	// функция "разобрать_дату". НЕ подразумевает usesDateTime - разбор
	// строки не зависит от rech_days_from_civil/rech_time_to_date.
	usesDateParse bool
	// usesTZ - нужен ли собственный TZif-читатель (tzdata.go) -
	// "время_как_дата_в_поясе"/"дата_в_поясе_как_время" (и метод
	// "д.в_поясе(...)", desugar в первую из них, internal/semantic/
	// datetime_methods.go) - подразумевает usesDateTime (rech_time_to_date_tz/
	// rech_date_to_time_tz зовут rech_time_to_date/rech_date_to_time).
	usesTZ bool
	// usesDayOfWeek - нужен ли rech_day_of_week (datetime_human.go) -
	// встроенная функция "день_недели" (и "д.является_выходным()") -
	// подразумевает usesDateTime (зовёт rech_days_from_civil).
	usesDayOfWeek bool
	// usesHumanDate - нужен ли rech_date_to_human (datetime_human.go) -
	// встроенная функция "дату_в_читаемом_виде" (и "д.в_читаемом_виде()") -
	// подразумевает usesDateTime (зовёт rech_date_to_time/rech_time_now).
	usesHumanDate bool
	// usesColor - нужны ли rech_hex_to_color/rech_color_to_hex (color.go) -
	// встроенные функции "rgbцвет_из_hex"/"rgbцвет_в_hex".
	usesColor bool
	// usesCookies - нужны ли rech_cookie_value/rech_cookie_string
	// (cookies.go) - встроенные функции "значение_куки"/"строка_куки".
	usesCookies bool
	// usesEnv - нужен ли rech_getenv (env.go) - встроенная функция
	// "получить_переменную_окружения".
	usesEnv bool
	// usesOptions - нужны ли rech_options/rech_set_options (runtime/
	// options) - встроенные функции "опции_проекта"/"установить_опции_проекта".
	usesOptions bool
	// usesCwd - нужен ли rech_cwd (runtime/process/cwd.go) - встроенная
	// функция "текущий_каталог". Подразумевает usesPanic (не удалось
	// определить рабочий каталог - тот же rech_panic, что и везде).
	usesCwd bool
	// usesCrypto - нужны ли rech_hash_hex/rech_hmac_sha256_hex/
	// rech_base64url_encode/rech_base64url_decode (crypto.go) - встроенные
	// функции "хеш"/"подпись_hmac_sha256"/"закодировать_base64url"/
	// "декодировать_base64url" - не зависит от typedefs (только "const
	// char *"), тем же принципом, что и usesStringOps/usesRandom.
	usesCrypto bool
	// usesTLS - нужна ли "слушать_tcp_защищённо" (TLS для http_сервера,
	// tls.go) - переключает rech_accept/rech_send/rech_recv/
	// rech_close_socket на TLS-осведомлённые версии (см. package doc
	// tls.go) и подключает OpenSSL (#include <openssl/ssl.h>, -lssl
	// -lcrypto - internal/toolchain/cc.go) - В ОТЛИЧИЕ от usesCrypto выше
	// (SHA-256/HMAC - собственная реализация, без внешней библиотеки):
	// настоящий TLS-стек с нуля - риск для безопасности, не место для
	// принципа "не тянуть внешнюю библиотеку".
	usesTLS bool
	// usesAES - нужны ли rech_aes_encrypt_hex/rech_aes_decrypt_hex (aes.go)
	// - встроенные функции "зашифровать"/"расшифровать" - подключает
	// OpenSSL EVP (#include <openssl/evp.h>/<openssl/rand.h>, -lcrypto -
	// internal/toolchain/cc.go) - ТОТ ЖЕ ДОВОД, что и у usesTLS выше:
	// аутентифицированное шифрование с нуля - риск для безопасности, не
	// место для "хватает ~100 строк своего кода" (в отличие от usesCrypto
	// - голых хеш-функций). Всегда идёт вместе с usesCrypto=true (ключ AES
	// - SHA-256 от пароля, см. package doc aes.go).
	usesAES bool
	// usesSigning - нужны ли rech_generate_private_key_pem/rech_get_public_
	// key_pem/rech_sign_hex/rech_verify_signature_hex (signing.go) -
	// встроенные функции "сгенерировать_приватный_ключ"/"получить_
	// публичный_ключ"/"подписать"/"проверить_подпись" - те же заголовки
	// OpenSSL EVP, что и usesAES (<openssl/evp.h>), плюс <openssl/pem.h>/
	// <openssl/bio.h> для PEM - ОТДЕЛЬНЫЙ флаг от usesAES (симметричное
	// шифрование и асимметричная подпись - разные builtin'ы, программа
	// может использовать одно без другого). Асимметричная криптография с
	// нуля - тот же риск для безопасности, что и у AES/TLS выше.
	usesSigning bool
	// usesHTTP2 - нужен ли биндинг к nghttp2 (http2.go, HTTP/2-транспорт) -
	// подключает <nghttp2/nghttp2.h> (-lnghttp2 - internal/toolchain/cc.go,
	// по маркеру этого #include) - тем же принципом, что и usesTLS/OpenSSL:
	// настоящая внешняя библиотека, не переиспользованный хелпер, эмитится
	// только когда программа реально вызвала одну из http2_*-функций.
	usesHTTP2 bool
	// usesImageCodec - нужен ли rech_decode_image_file/rech_encode_
	// image_file (imagecodec.go, диспетчер по значению "ФорматИзображения")
	// - встроенные функции "декодировать_изображение"/"закодировать_
	// изображение" - подключает И libpng, И libjpeg разом (#include
	// <png.h>/<jpeglib.h>, -lpng -ljpeg - internal/toolchain/cc.go) - формат
	// выбирается РАНТАЙМ-значением параметра, не известен на этапе
	// компиляции самого Rech-компилятора, значит обе ветки диспетчера (и
	// обе библиотеки) нужны программе, вызвавшей любую из двух функций,
	// независимо от того, какой конкретно формат встретится в реальном
	// запуске - третий срез работы с изображениями,
	// настоящее сжатие - внешняя библиотека, тем же принципом, что и
	// usesTLS/usesHTTP2 выше.
	usesImageCodec bool
	// usesGRPC - нужен ли grpcSessionOpsCode (grpc.go) - length-prefix
	// фрейминг поверх уже сгенерированного HTTP/2-рантайма (usesHTTP2
	// подразумевается: gRPC-код зовёт rech_http2_* по имени, см. package doc
	// grpc.go) - эмитится только когда программа реально вызвала одну из
	// grpc_*-функций.
	usesGRPC bool
	// usesGRPCS - нужен ли grpcsListenAndConnectCode (grpcs.go) - "слушать_
	// grpcs"/"новая_grpcs_сессия", TLS+ALPN "h2" - подразумевает usesHTTP2
	// (серверная сторона - обычная http2_принять_сессию, см. package doc
	// grpcs.go) И usesTLS (свой SSL_CTX поверх уже готового TLS-биндинга,
	// tls.go) - выставляется вместе с ними в диспетчеризации ниже, не
	// самостоятельно.
	usesGRPCS bool
	// usesNumBase - нужны ли rech_int_to_hex/rech_int_from_hex и то же для
	// oct/bin (numbase.go) - "целое_в_*"/"целое_из_*".
	usesNumBase bool
	// usesSleep - нужен ли rech_sleep_ms (process.go) - "спать_мс".
	usesSleep bool
	// usesExit - "выйти" - зовёт exit() напрямую (<stdlib.h>, см. её
	// включение по этому же флагу - includesStdlibH).
	usesExit bool
	// usesShutdownFlag - нужен ли rech_shutdown_requested (shutdown.go) -
	// встроенная функция "запрошена_остановка" - регистрирует обработчик
	// SIGINT/SIGTERM лениво, при первом использовании программой (см. её
	// package doc).
	usesShutdownFlag bool
	// usesSignals - нужен ли rech_got_signal (signals.go) - встроенная
	// функция "получен_сигнал" (докстрока там же).
	usesSignals bool
	// usesConsole - нужен ли console.RuntimeCode (runtime/console) - встроенные
	// функции "установить_сырой_режим"/"ширина_терминала"/"высота_терминала".
	usesConsole bool
	// usesNonBlockingRead - нужен ли rech_can_read (nonblocking_read.go) -
	// встроенная функция "можно_прочитать_байт" - отдельный от usesConsole флаг,
	// хотя мотивирующее применение то же (TUI) - работает с ЛЮБЫМ Файл, не
	// только терминалом, и не переключает режим терминала сама по себе.
	usesNonBlockingRead bool
	// usesActiveTaskWait - нужен ли rech_wait_all_tasks (active_tasks.go) -
	// встроенная функция "дождаться_всех_задач" - отдельный от usesThreads
	// флаг (irGenCtx, не builtinFlags - builtinCallCode не видит ctx
	// целиком), хотя оба гейтят один и тот же счётчик: программа может
	// звать "дождаться_всех_задач" без "запустить" вообще (бессмысленно,
	// но не ошибка - счётчик всегда 0).
	usesActiveTaskWait bool
	// usesStringSplit - нужен ли rech_split_string (stringsplit.go) -
	// встроенная функция "разбить" (строка, разделитель): Список<Строка>.
	// Подразумевает usesPanic (пустой разделитель - ошибка, см.
	// rtmsg.SplitEmptySeparator).
	usesStringSplit bool
	// usesRegex - нужен ли rech_regex_find_all (regex.go) - встроенная
	// функция "регулярное" (строка, шаблон): Список<Совпадение> - гейтит
	// "#include <regex.h>"/"#include <locale.h>" (см. её package doc -
	// setlocale(LC_ALL, "C.UTF-8") обязателен для кириллицы в "\w"/классах
	// символов). Подразумевает usesPanic (невалидный шаблон - rech_panic).
	usesRegex bool
	// usesHTTPHeaders - нужен ли rech_header_value (httpheaders.go) -
	// встроенная функция "значение_заголовка" (заголовки, имя): ?Строка -
	// общий разбор строки заголовков Запрос/Ответ, не привязан к cookies.
	usesHTTPHeaders bool
	// usesHTTPHeaderValues - нужен ли rech_header_values (httpheaders.go) -
	// встроенная функция "значения_заголовка" (заголовки, имя): Список<Строка> -
	// тот же разбор, но ВСЕ совпадения, не только первое (повторяющиеся
	// заголовки). Отдельный флаг от usesHTTPHeaders - программа может
	// использовать только одну из двух функций.
	usesHTTPHeaderValues bool
	// usesSubprocess - нужен ли subprocessRuntimeCode (subprocess.go) -
	// встроенные функции "запустить_процесс"/"дождаться_процесса"/
	// "выполнить_команду". Отдельный от usesSignals флаг (мотивирующее
	// применение то же - управление внешними процессами, но "Процесс"/
	// "РезультатКоманды" не имеют отношения к сигналам ОС как таковым).
	usesSubprocess bool
	// usesProcMem - нужен ли procMemRuntimeCode (procmem.go) - встроенные
	// функции "подключиться_к_процессу"/"отключиться_от_процесса"/
	// "прочитать_память"/"записать_память" (мини-отладчик). Отдельный от
	// usesSubprocess флаг - разная мотивация (управление СВОИМ дочерним
	// процессом против чтения памяти ЛЮБОГО процесса по pid) и разные
	// системные заголовки (ptrace/process_vm_readv, не fork/execvp).
	usesProcMem bool
	// usesProcMemFind - нужен ли procMemFindHelper (procmem.go) -
	// встроенная функция "найти_байты" - отдельный от usesProcMem флаг:
	// сканирование всего адресного пространства - самостоятельная,
	// заметно более тяжёлая операция, не нужная программе, которая только
	// читает/пишет по уже известному адресу.
	usesProcMemFind bool
	// usesProcRegs - нужен ли procRegsRuntimeCode (procregs.go) -
	// встроенные функции "регистры_процесса"/"установить_регистры_
	// процесса"/"установить_точку_останова"/"снять_точку_останова"/
	// "возобновить_процесс" (мини-отладчик, tier3) - гейтит "#include
	// <sys/user.h>" (struct user_regs_struct) на Linux.
	usesProcRegs bool
	// usesKeyboard - нужен ли keyboard.RuntimeCode (runtime/keyboard) -
	// встроенная функция "прочитать_код_клавиши" - раскладко-независимый
	// физический код клавиши (evdev на Linux, ReadConsoleInput на
	// Windows), отдельный от usesConsole/usesNonBlockingRead - другой
	// источник данных (устройство evdev/консольные события ввода, не
	// stdin), не использует rech_can_read/rech_set_raw_mode.
	usesKeyboard bool
}

// builtinCallCode генерирует C-вызов встроенной функции (internal/builtins,
// шаг 8) - имя и типы аргументов уже проверены до этого места (internal/
// semantic), здесь только выбор конкретного C-вызова и включение нужных
// runtime-флагов (математика - <math.h>, ввод - rech_read_*, тоже требует
// usesPanic - некорректный формат ввода/конец ввода паникуют). ok == false -
// name не встроенная функция, вызывающий код использует обычный путь
// (mangleName).
func builtinCallCode(flags *builtinFlags, name string, args []string) (string, bool) {
	switch name {
	case "корень":
		flags.usesMath = true
		return fmt.Sprintf("sqrt(%s)", args[0]), true
	case "степень":
		flags.usesMath = true
		return fmt.Sprintf("pow(%s, %s)", args[0], args[1]), true
	case "округлить":
		flags.usesMath = true
		return fmt.Sprintf("(long long)llround(%s)", args[0]), true
	case "потолок":
		flags.usesMath = true
		return fmt.Sprintf("(long long)ceil(%s)", args[0]), true
	case "пол":
		flags.usesMath = true
		return fmt.Sprintf("(long long)floor(%s)", args[0]), true
	case "модуль":
		flags.usesMath = true
		return fmt.Sprintf("fabs(%s)", args[0]), true
	case "экспонента":
		flags.usesMath = true
		return fmt.Sprintf("exp(%s)", args[0]), true
	case "синус":
		flags.usesMath = true
		return fmt.Sprintf("sin(%s)", args[0]), true
	case "косинус":
		flags.usesMath = true
		return fmt.Sprintf("cos(%s)", args[0]), true
	case "тангенс":
		flags.usesMath = true
		return fmt.Sprintf("tan(%s)", args[0]), true
	case "арксинус":
		flags.usesMath = true
		return fmt.Sprintf("asin(%s)", args[0]), true
	case "арккосинус":
		flags.usesMath = true
		return fmt.Sprintf("acos(%s)", args[0]), true
	case "арктангенс":
		flags.usesMath = true
		return fmt.Sprintf("atan(%s)", args[0]), true
	case "арктангенс2":
		flags.usesMath = true
		return fmt.Sprintf("atan2(%s, %s)", args[0], args[1]), true
	case "логарифм":
		flags.usesMath = true
		return fmt.Sprintf("log(%s)", args[0]), true
	case "логарифм2":
		flags.usesMath = true
		return fmt.Sprintf("log2(%s)", args[0]), true
	case "логарифм10":
		flags.usesMath = true
		return fmt.Sprintf("log10(%s)", args[0]), true
	case "минимум":
		flags.usesMath = true
		return fmt.Sprintf("fmin(%s, %s)", args[0], args[1]), true
	case "максимум":
		flags.usesMath = true
		return fmt.Sprintf("fmax(%s, %s)", args[0], args[1]), true
	case "пи":
		flags.usesMath = true
		return "3.14159265358979323846", true
	case "абсолютное_значение_целого":
		return fmt.Sprintf("llabs(%s)", args[0]), true
	case "знак":
		flags.usesMath = true
		flags.usesIntSign = true
		return fmt.Sprintf("rech_sign(%s)", args[0]), true
	case "наименьшее":
		flags.usesIntMinMax = true
		return fmt.Sprintf("rech_min_int(%s, %s)", args[0], args[1]), true
	case "наибольшее":
		flags.usesIntMinMax = true
		return fmt.Sprintf("rech_max_int(%s, %s)", args[0], args[1]), true
	case "ограничить":
		flags.usesClamp = true
		return fmt.Sprintf("rech_clamp(%s, %s, %s)", args[0], args[1], args[2]), true
	case "остаток":
		flags.usesMath = true
		return fmt.Sprintf("fmod(%s, %s)", args[0], args[1]), true
	case "степень_целого":
		flags.usesIntPow = true
		return fmt.Sprintf("rech_int_pow(%s, %s)", args[0], args[1]), true
	case "синус_гиперболический":
		flags.usesMath = true
		return fmt.Sprintf("sinh(%s)", args[0]), true
	case "косинус_гиперболический":
		flags.usesMath = true
		return fmt.Sprintf("cosh(%s)", args[0]), true
	case "тангенс_гиперболический":
		flags.usesMath = true
		return fmt.Sprintf("tanh(%s)", args[0]), true
	case "арксинус_гиперболический":
		flags.usesMath = true
		return fmt.Sprintf("asinh(%s)", args[0]), true
	case "арккосинус_гиперболический":
		flags.usesMath = true
		return fmt.Sprintf("acosh(%s)", args[0]), true
	case "арктангенс_гиперболический":
		flags.usesMath = true
		return fmt.Sprintf("atanh(%s)", args[0]), true
	case "экспонента_минус_один":
		flags.usesMath = true
		return fmt.Sprintf("expm1(%s)", args[0]), true
	case "логарифм_плюс_один":
		flags.usesMath = true
		return fmt.Sprintf("log1p(%s)", args[0]), true
	case "гипотенуза":
		flags.usesMath = true
		return fmt.Sprintf("hypot(%s, %s)", args[0], args[1]), true
	case "бесконечно":
		flags.usesMath = true
		return fmt.Sprintf("(isinf(%s) != 0)", args[0]), true
	case "не_число":
		flags.usesMath = true
		return fmt.Sprintf("(isnan(%s) != 0)", args[0]), true
	case "конечно":
		flags.usesMath = true
		return fmt.Sprintf("(isfinite(%s) != 0)", args[0]), true
	case "почти_равно":
		// То же правило, что builtins.AlmostEqualTolerance/interp.
		flags.usesMath = true
		return fmt.Sprintf("({ double rech_ae_a = (%s), rech_ae_b = (%s), rech_ae_t = (%s); rech_ae_a == rech_ae_b || fabs(rech_ae_a - rech_ae_b) <= rech_ae_t * fmax(1.0, fmax(fabs(rech_ae_a), fabs(rech_ae_b))); })", args[0], args[1], args[2]), true
	case "прочитать_строку":
		flags.usesConsoleInput = true
		flags.usesPanic = true
		return "rech_read_line()", true
	case "прочитать_целое":
		flags.usesConsoleInput = true
		flags.usesPanic = true
		return "rech_read_int()", true
	case "прочитать_число":
		flags.usesConsoleInput = true
		flags.usesPanic = true
		return "rech_read_float()", true
	case "открыть":
		flags.usesFileIO = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_open(%s)", args[0]), true
	case "открыть_для_записи":
		flags.usesFileIO = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_open_write(%s)", args[0]), true
	case "открыть_для_дозаписи":
		flags.usesFileIO = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_open_append(%s)", args[0]), true
	case "прочитать":
		flags.usesFileIO = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_read(%s, %s)", args[0], args[1]), true
	case "записать":
		flags.usesFileIO = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_write(%s, %s)", args[0], args[1]), true
	case "закрыть":
		flags.usesFileIO = true
		return fmt.Sprintf("rech_close(%s)", args[0]), true
	case "прочитать_файл":
		flags.usesFileIO = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_read_whole_file(%s)", args[0]), true
	case "записать_в_файл":
		flags.usesFileIO = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_write_file(%s, %s)", args[0], args[1]), true
	case "прочитать_байты":
		flags.usesFileIO = true
		flags.usesBytesIO = true
		flags.usesByteListWrap = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_read_bytes(%s, %s)", args[0], args[1]), true
	case "записать_байты":
		flags.usesFileIO = true
		flags.usesBytesIO = true
		flags.usesByteListWrap = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_write_bytes(%s, %s)", args[0], args[1]), true
	case "прочитать_файл_байты":
		flags.usesFileIO = true
		flags.usesBytesIO = true
		flags.usesByteListWrap = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_read_whole_file_bytes(%s)", args[0]), true
	case "записать_в_файл_байты":
		flags.usesFileIO = true
		flags.usesBytesIO = true
		flags.usesByteListWrap = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_write_file_bytes(%s, %s)", args[0], args[1]), true
	case "строка_из_байт":
		flags.usesByteListWrap = true
		flags.usesByteStringConv = true
		return fmt.Sprintf("rech_string_from_bytes(%s)", args[0]), true
	case "байты_из_строки":
		flags.usesByteListWrap = true
		flags.usesByteStringConv = true
		return fmt.Sprintf("rech_bytes_from_string(%s)", args[0]), true
	case "разобрать_multipart":
		flags.usesByteListWrap = true
		flags.usesMultipart = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_parse_multipart(%s, %s)", args[0], args[1]), true
	case "принять_http_байты":
		flags.usesHTTPServer = true
		flags.usesHTTPBytes = true
		flags.usesByteListWrap = true
		flags.usesSockets = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_http_accept_request_bytes(%s)", args[0]), true
	case "отправить_http_ответ_байты":
		flags.usesHTTPServer = true
		flags.usesHTTPBytes = true
		flags.usesByteListWrap = true
		flags.usesSockets = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_http_send_response_bytes(%s, %s)", args[0], args[1]), true
	case "дописать_в_файл":
		flags.usesFileIO = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_append_file(%s, %s)", args[0], args[1]), true
	case "сетевой_узел":
		flags.usesSockets = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_network_node(%s, %s, %s)", args[0], args[1], args[2]), true
	case "принять":
		flags.usesSockets = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_accept(%s)", args[0]), true
	case "установить_таймаут":
		flags.usesSockets = true
		return fmt.Sprintf("rech_set_timeout(%s, %s)", args[0], args[1]), true
	case "запрошена_остановка":
		flags.usesShutdownFlag = true
		return "rech_shutdown_requested()", true
	case "получен_сигнал":
		flags.usesSignals = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_got_signal(%s)", args[0]), true
	case "отправить_сигнал":
		flags.usesSignals = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_send_signal(%s, %s)", args[0], args[1]), true
	case "запустить_процесс":
		flags.usesSubprocess = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_spawn_process(%s, %s)", args[0], args[1]), true
	case "дождаться_процесса":
		flags.usesSubprocess = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_wait_process(%s)", args[0]), true
	case "выполнить_команду":
		flags.usesSubprocess = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_run_command(%s, %s)", args[0], args[1]), true
	case "подключиться_к_процессу":
		flags.usesProcMem = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_proc_attach(%s)", args[0]), true
	case "отключиться_от_процесса":
		flags.usesProcMem = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_proc_detach(%s)", args[0]), true
	case "прочитать_память":
		flags.usesProcMem = true
		flags.usesByteListWrap = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_proc_read(%s, %s, %s)", args[0], args[1], args[2]), true
	case "записать_память":
		flags.usesProcMem = true
		flags.usesByteListWrap = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_proc_write(%s, %s, %s)", args[0], args[1], args[2]), true
	case "найти_байты":
		flags.usesProcMemFind = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_proc_find(%s, %s)", args[0], args[1]), true
	case "регистры_процесса":
		flags.usesProcMem = true // rech_win_session_* (procmem.go) - зависимость procregs.go
		flags.usesProcRegs = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_proc_get_regs(%s)", args[0]), true
	case "установить_регистры_процесса":
		flags.usesProcMem = true // rech_win_session_* (procmem.go) - зависимость procregs.go
		flags.usesProcRegs = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_proc_set_regs(%s, %s)", args[0], args[1]), true
	case "установить_точку_останова":
		flags.usesProcMem = true // rech_win_session_* (procmem.go) - зависимость procregs.go
		flags.usesProcRegs = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_proc_set_breakpoint(%s, %s)", args[0], args[1]), true
	case "снять_точку_останова":
		flags.usesProcMem = true // rech_win_session_* (procmem.go) - зависимость procregs.go
		flags.usesProcRegs = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_proc_remove_breakpoint(%s, %s)", args[0], args[1]), true
	case "возобновить_процесс":
		flags.usesProcMem = true // rech_win_session_* (procmem.go) - зависимость procregs.go
		flags.usesProcRegs = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_proc_resume(%s)", args[0]), true
	case "установить_сырой_режим":
		flags.usesConsole = true
		return fmt.Sprintf("rech_set_raw_mode(%s)", args[0]), true
	case "ширина_терминала":
		flags.usesConsole = true
		return "rech_terminal_width()", true
	case "высота_терминала":
		flags.usesConsole = true
		return "rech_terminal_height()", true
	case "можно_прочитать_байт":
		flags.usesNonBlockingRead = true
		return fmt.Sprintf("rech_can_read(%s, %s)", args[0], args[1]), true
	case "прочитать_код_клавиши":
		flags.usesKeyboard = true
		return fmt.Sprintf("rech_read_key_code(%s)", args[0]), true
	case "дождаться_всех_задач":
		flags.usesActiveTaskWait = true
		return fmt.Sprintf("rech_wait_all_tasks(%s)", args[0]), true
	case "отправить":
		flags.usesSockets = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_send(%s, %s)", args[0], args[1]), true
	case "получить":
		flags.usesSockets = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_recv(%s, %s)", args[0], args[1]), true
	case "получить_от":
		flags.usesSockets = true
		flags.usesUDPDatagram = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_recv_from(%s, %s)", args[0], args[1]), true
	case "отправить_в":
		flags.usesSockets = true
		flags.usesUDPDatagram = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_send_to(%s, %s, %s, %s)", args[0], args[1], args[2], args[3]), true
	case "закрыть_сокет":
		flags.usesSockets = true
		return fmt.Sprintf("rech_close_socket(%s)", args[0]), true
	case "слушать_tcp_защищённо":
		flags.usesSockets = true
		flags.usesTLS = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_listen_tcp_secure(%s, %s, %s)", args[0], args[1], args[2]), true
	case "слушать_grpcs":
		flags.usesSockets = true
		flags.usesTLS = true
		flags.usesHTTP2 = true
		flags.usesGRPCS = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_listen_tcp_grpcs(%s, %s, %s)", args[0], args[1], args[2]), true
	case "новая_grpcs_сессия":
		flags.usesSockets = true
		flags.usesTLS = true
		flags.usesHTTP2 = true
		flags.usesGRPCS = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_grpcs_new_session(%s, %s)", args[0], args[1]), true
	case "целое_в_hex":
		flags.usesNumBase = true
		return fmt.Sprintf("rech_int_to_hex(%s)", args[0]), true
	case "целое_из_hex":
		flags.usesNumBase = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_int_from_hex(%s)", args[0]), true
	case "целое_в_oct":
		flags.usesNumBase = true
		return fmt.Sprintf("rech_int_to_oct(%s)", args[0]), true
	case "целое_из_oct":
		flags.usesNumBase = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_int_from_oct(%s)", args[0]), true
	case "целое_в_bin":
		flags.usesNumBase = true
		return fmt.Sprintf("rech_int_to_bin(%s)", args[0]), true
	case "целое_из_bin":
		flags.usesNumBase = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_int_from_bin(%s)", args[0]), true
	case "спать_мс":
		flags.usesSleep = true
		return fmt.Sprintf("rech_sleep_ms(%s)", args[0]), true
	case "выйти":
		flags.usesExit = true
		return fmt.Sprintf("exit((int)(%s))", args[0]), true
	case "http2_принять_сессию":
		flags.usesHTTP2 = true
		flags.usesSockets = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_http2_accept_session(%s)", args[0]), true
	case "новая_http2_сессия":
		flags.usesHTTP2 = true
		flags.usesSockets = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_http2_new_session(%s, %s)", args[0], args[1]), true
	case "http2_закрыть_сессию":
		flags.usesHTTP2 = true
		return fmt.Sprintf("rech_http2_close_session(%s)", args[0]), true
	case "http2_принять_поток":
		flags.usesHTTP2 = true
		return fmt.Sprintf("rech_http2_accept_stream(%s)", args[0]), true
	case "http2_открыть_поток":
		flags.usesHTTP2 = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_http2_open_stream(%s, %s, %s)", args[0], args[1], args[2]), true
	case "http2_путь":
		flags.usesHTTP2 = true
		return fmt.Sprintf("rech_http2_path(%s)", args[0]), true
	case "http2_метод":
		flags.usesHTTP2 = true
		return fmt.Sprintf("rech_http2_method(%s)", args[0]), true
	case "http2_статус":
		flags.usesHTTP2 = true
		return fmt.Sprintf("rech_http2_status(%s)", args[0]), true
	case "http2_заголовок":
		flags.usesHTTP2 = true
		return fmt.Sprintf("rech_http2_header(%s, %s)", args[0], args[1]), true
	case "http2_прочитать_данные":
		flags.usesHTTP2 = true
		flags.usesByteListWrap = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_http2_read_data(%s, %s)", args[0], args[1]), true
	case "http2_прочитать_всё":
		flags.usesHTTP2 = true
		flags.usesByteListWrap = true
		return fmt.Sprintf("rech_http2_read_all(%s)", args[0]), true
	case "http2_отправить_заголовки":
		flags.usesHTTP2 = true
		return fmt.Sprintf("rech_http2_send_headers(%s, %s)", args[0], args[1]), true
	case "http2_отправить_данные":
		flags.usesHTTP2 = true
		return fmt.Sprintf("rech_http2_send_data(%s, %s)", args[0], args[1]), true
	case "http2_отправить_трейлер":
		flags.usesHTTP2 = true
		return fmt.Sprintf("rech_http2_send_trailer(%s, %s, %s)", args[0], args[1], args[2]), true
	case "http2_завершить_поток":
		flags.usesHTTP2 = true
		return fmt.Sprintf("rech_http2_finish_stream(%s)", args[0]), true
	case "grpc_открыть_поток":
		flags.usesHTTP2 = true
		flags.usesGRPC = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_grpc_open_stream(%s, %s)", args[0], args[1]), true
	case "grpc_начать_ответ":
		flags.usesHTTP2 = true
		flags.usesGRPC = true
		return fmt.Sprintf("rech_grpc_send_headers(%s)", args[0]), true
	case "grpc_прочитать_сообщение":
		flags.usesHTTP2 = true
		flags.usesGRPC = true
		flags.usesByteListWrap = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_grpc_read_message(%s)", args[0]), true
	case "grpc_отправить_сообщение":
		flags.usesHTTP2 = true
		flags.usesGRPC = true
		flags.usesByteListWrap = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_grpc_send_message(%s, %s, %s)", args[0], args[1], args[2]), true
	case "grpc_завершить":
		flags.usesHTTP2 = true
		flags.usesGRPC = true
		return fmt.Sprintf("rech_grpc_finish(%s, %s, %s)", args[0], args[1], args[2]), true
	case "grpc_статус":
		flags.usesHTTP2 = true
		flags.usesGRPC = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_grpc_status(%s)", args[0]), true
	case "grpc_сообщение_ошибки":
		flags.usesHTTP2 = true
		flags.usesGRPC = true
		return fmt.Sprintf("rech_grpc_error_message(%s)", args[0]), true
	case "запрос":
		flags.usesHTTP = true
		flags.usesSockets = true
		flags.usesPanic = true
		// usesTLS - "адрес" запроса решается только в РАНТАЙМЕ ("https://"
		// префикс - обычная Строка, не литерал, известный на этапе
		// компиляции), значит rech_http_request обязана уметь TLS
		// безусловно, как только программа хоть раз вызывает "запрос" -
		// см. package doc tls.go, tlsConnectCode (HTTP highload пункт 5).
		flags.usesTLS = true
		return fmt.Sprintf("rech_http_request(%s)", args[0]), true
	case "открыть_websocket", "принять_websocket", "websocket_отправить", "websocket_отправить_байты",
		"websocket_получить", "websocket_получить_байты", "websocket_закрыть":
		flags.usesWebSocket = true
		flags.usesSockets = true
		flags.usesTLS = true
		flags.usesPanic = true
		flags.usesHTTPHeaders = true
		flags.usesByteListWrap = true
		return fmt.Sprintf("%s(%s)", websocketCFuncs[name], strings.Join(args, ", ")), true
	case httpStreamFuncName:
		flags.usesHTTP = true
		flags.usesHTTPStream = true
		flags.usesSockets = true
		flags.usesPanic = true
		flags.usesTLS = true
		return fmt.Sprintf("rech_http_request_stream(%s, %s)", args[0], args[1]), true
	case "принять_http":
		flags.usesHTTPServer = true
		flags.usesSockets = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_http_accept_request(%s)", args[0]), true
	case "отправить_http_ответ":
		flags.usesHTTPServer = true
		flags.usesSockets = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_http_send_response(%s, %s)", args[0], args[1]), true
	case "параметры_пути":
		flags.usesQueryParams = true
		return fmt.Sprintf("rech_query_params(%s)", args[0]), true
	case "разбить":
		flags.usesStringSplit = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_split_string(%s, %s)", args[0], args[1]), true
	case "регулярное":
		flags.usesRegex = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_regex_find_all(%s, %s)", args[0], args[1]), true
	case "длина_строки":
		flags.usesStringOps = true
		return fmt.Sprintf("rech_string_length(%s)", args[0]), true
	case "подстрока":
		flags.usesStringOps = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_substring(%s, %s, %s)", args[0], args[1], args[2]), true
	case "позиция_в_строке":
		flags.usesStringOps = true
		return fmt.Sprintf("rech_string_find(%s, %s)", args[0], args[1]), true
	case "обрезать":
		flags.usesStringOps = true
		return fmt.Sprintf("rech_string_trim(%s)", args[0]), true
	case "в_верхний_регистр":
		flags.usesStringText = true
		return fmt.Sprintf("rech_string_upper(%s)", args[0]), true
	case "в_нижний_регистр":
		flags.usesStringText = true
		return fmt.Sprintf("rech_string_lower(%s)", args[0]), true
	case "заменить":
		flags.usesStringText = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_string_replace(%s, %s, %s)", args[0], args[1], args[2]), true
	case "начинается_с":
		flags.usesStringText = true
		return fmt.Sprintf("rech_string_starts_with(%s, %s)", args[0], args[1]), true
	case "заканчивается_на":
		flags.usesStringText = true
		return fmt.Sprintf("rech_string_ends_with(%s, %s)", args[0], args[1]), true
	case "случайное":
		flags.usesRandom = true
		return "rech_random()", true
	case "случайное_целое":
		flags.usesRandom = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_random_int(%s, %s)", args[0], args[1]), true
	case "время":
		flags.usesDateTime = true
		flags.usesTimeUnits = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_time_now_in(%s)", args[0]), true
	case "время_как_дата":
		flags.usesDateTime = true
		return fmt.Sprintf("rech_time_to_date(%s)", args[0]), true
	case "дата_как_время":
		flags.usesDateTime = true
		return fmt.Sprintf("rech_date_to_time(%s)", args[0]), true
	case "дату_в_строку":
		flags.usesDateTime = true
		return fmt.Sprintf("rech_date_to_string(%s)", args[0]), true
	case "разобрать_дату":
		flags.usesDateParse = true
		return fmt.Sprintf("rech_parse_date(%s)", args[0]), true
	case "время_как_дата_в_поясе":
		flags.usesDateTime = true
		flags.usesTZ = true
		return fmt.Sprintf("rech_time_to_date_tz(%s, %s)", args[0], args[1]), true
	case "дата_в_поясе_как_время":
		flags.usesDateTime = true
		flags.usesTZ = true
		return fmt.Sprintf("rech_date_to_time_tz(%s, %s)", args[0], args[1]), true
	case "день_недели":
		flags.usesDateTime = true
		flags.usesDayOfWeek = true
		return fmt.Sprintf("rech_day_of_week(%s)", args[0]), true
	case "дату_в_читаемом_виде":
		flags.usesDateTime = true
		flags.usesHumanDate = true
		return fmt.Sprintf("rech_date_to_human(%s)", args[0]), true
	case "rgbцвет_из_hex":
		flags.usesColor = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_hex_to_color(%s)", args[0]), true
	case "rgbцвет_в_hex":
		flags.usesColor = true
		return fmt.Sprintf("rech_color_to_hex(%s)", args[0]), true
	case "декодировать_изображение":
		flags.usesImageCodec = true
		flags.usesByteListWrap = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_decode_image_file(%s, (int)(%s))", args[0], args[1]), true
	case "закодировать_изображение":
		flags.usesImageCodec = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_encode_image_file(%s, %s, %s, %s, (int)(%s), %s)", args[0], args[1], args[2], args[3], args[4], args[5]), true
	case "значение_куки":
		flags.usesCookies = true
		return fmt.Sprintf("rech_cookie_value((%s).%s, %s)", args[0], mangleField("заголовки"), args[1]), true
	case "значение_заголовка":
		flags.usesHTTPHeaders = true
		return fmt.Sprintf("rech_header_value(%s, %s)", args[0], args[1]), true
	case "значения_заголовка":
		flags.usesHTTPHeaderValues = true
		return fmt.Sprintf("rech_header_values(%s, %s)", args[0], args[1]), true
	case "получить_переменную_окружения":
		flags.usesEnv = true
		return fmt.Sprintf("rech_getenv(%s)", args[0]), true
	case "опции_проекта":
		flags.usesOptions = true
		return "rech_options()", true
	case "установить_опции_проекта":
		flags.usesOptions = true
		return fmt.Sprintf("rech_set_options(%s)", args[0]), true
	case "строка_куки":
		flags.usesCookies = true
		return fmt.Sprintf("rech_cookie_string(%s, %s, %s)", args[0], args[1], args[2]), true
	case "подключиться_к_бд":
		flags.usesPanic = true
		return fmt.Sprintf("rech_db_connect(%s)", args[0]), true
	case "запросить":
		flags.usesPanic = true
		return fmt.Sprintf("rech_db_query(%s, %s, %s)", args[0], args[1], args[2]), true
	case "выполнить":
		flags.usesPanic = true
		return fmt.Sprintf("rech_db_exec(%s, %s, %s)", args[0], args[1], args[2]), true
	case "закрыть_бд":
		return fmt.Sprintf("rech_db_close(%s)", args[0]), true
	case "состояние_бд":
		return fmt.Sprintf("rech_db_pool_state(%s)", args[0]), true
	case "начать_транзакцию":
		flags.usesPanic = true
		return fmt.Sprintf("%s(%s, %s)", dbRunTransactionFunc, args[0], args[1]), true
	case "стандартный_ввод":
		flags.usesFileIO = true
		return "stdin", true
	case "стандартный_вывод":
		flags.usesFileIO = true
		return "stdout", true
	case "стандартный_вывод_ошибок":
		flags.usesFileIO = true
		return "stderr", true
	case "текущая_ос":
		flags.usesCurrentOS = true
		return "rech_current_os", true
	case "текущий_каталог":
		flags.usesCwd = true
		flags.usesPanic = true
		return "rech_cwd()", true
	case "содержит":
		// usesStrCmp - тот же флаг, что и у "==" между Строка - оба нужны
		// исключительно за <string.h>, здесь - за strstr.
		flags.usesStrCmp = true
		return fmt.Sprintf("(strstr(%s, %s) != NULL)", args[0], args[1]), true
	case "хеш":
		flags.usesCrypto = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_hash_hex((int)(%s), %s)", args[0], args[1]), true
	case "подпись_hmac_sha256":
		flags.usesCrypto = true
		return fmt.Sprintf("rech_hmac_sha256_hex(%s, %s)", args[0], args[1]), true
	case "закодировать_base64url":
		flags.usesCrypto = true
		return fmt.Sprintf("rech_base64url_encode(%s)", args[0]), true
	case "декодировать_base64url":
		flags.usesCrypto = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_base64url_decode(%s)", args[0]), true
	case "зашифровать":
		flags.usesCrypto = true
		flags.usesAES = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_aes_encrypt_hex(%s, %s)", args[0], args[1]), true
	case "расшифровать":
		flags.usesCrypto = true
		flags.usesAES = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_aes_decrypt_hex(%s, %s)", args[0], args[1]), true
	case "сгенерировать_приватный_ключ":
		flags.usesCrypto = true
		flags.usesSigning = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_generate_private_key_pem((int)(%s))", args[0]), true
	case "получить_публичный_ключ":
		flags.usesCrypto = true
		flags.usesSigning = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_get_public_key_pem(%s)", args[0]), true
	case "подписать":
		flags.usesCrypto = true
		flags.usesSigning = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_sign_hex(%s, %s)", args[0], args[1]), true
	case "проверить_подпись":
		flags.usesCrypto = true
		flags.usesSigning = true
		flags.usesPanic = true
		return fmt.Sprintf("rech_verify_signature_hex(%s, %s, %s)", args[0], args[1], args[2]), true
	default:
		return "", false
	}
}

const strConcatHelper = `static char *rech_str_concat(const char *a, const char *b) {
    size_t la = strlen(a), lb = strlen(b);
    char *out = malloc(la + lb + 1);
    memcpy(out, a, la);
    memcpy(out + la, b, lb);
    out[la + lb] = '\0';
    return out;
}
`

// consoleInitHelper - на Windows консоль по умолчанию не в UTF-8 (легаси
// OEM-кодовая страница, например 866) - вывод/ввод кириллицы (все сообщения
// компилятора и рантайма Rech - на русском) без этого превращается в
// нечитаемый мусор, хотя сам код везде корректный UTF-8 (см. lexer.
// ValidateUTF8). rech_init_console вызывается один раз, первой инструкцией
// main() - переключает кодовую страницу консоли на UTF-8 для ввода и
// вывода сразу для всего процесса. На Linux/macOS терминал и так в UTF-8 -
// функция там пустая, а не отсутствующая (чтобы вызов из main() был
// безусловным, без #ifdef на стороне вызывающего кода).
const consoleInitHelper = `#ifdef _WIN32
static void rech_init_console(void) {
    SetConsoleOutputCP(CP_UTF8);
    SetConsoleCP(CP_UTF8);
}
#else
static void rech_init_console(void) {}
#endif
`

// argsGlobals - rech_argc/rech_argv + rech_init_args, объявлены всегда:
// main() зовёт rech_init_args(argc, argv) в начале "главная", параметр
// "главная(аргументы: Список<Строка>)" собирается из них (rech_main_args,
// main_args.go).
//
// На Windows игнорирует свои же параметры и вместо этого перечитывает
// аргументы через CommandLineToArgvW (нужен -lshell32, internal/toolchain)
// - argv, который сам даёт CRT в main(int argc, char **argv), закодирован
// в активной ANSI-кодовой странице процесса, не UTF-8 (тот же класс
// проблемы, что и у путей к файлам в internal/compiler.compileProgram и у
// вывода кириллицы в rech_init_console выше - Windows-API вообще нигде не
// говорит по умолчанию на UTF-8, только через явные Wide-варианты).
const argsGlobals = `static int rech_argc = 0;
static char **rech_argv = NULL;

#ifdef _WIN32
static void rech_init_args(int argc, char **argv) {
    (void)argc;
    (void)argv;
    int wargc = 0;
    LPWSTR *wargv = CommandLineToArgvW(GetCommandLineW(), &wargc);
    rech_argc = wargc;
    rech_argv = malloc(sizeof(char *) * (size_t)wargc);
    for (int i = 0; i < wargc; i++) {
        int len = WideCharToMultiByte(CP_UTF8, 0, wargv[i], -1, NULL, 0, NULL, NULL);
        char *buf = malloc((size_t)len);
        WideCharToMultiByte(CP_UTF8, 0, wargv[i], -1, buf, len, NULL, NULL);
        rech_argv[i] = buf;
    }
    LocalFree(wargv);
}
#else
static void rech_init_args(int argc, char **argv) {
    rech_argc = argc;
    rech_argv = argv;
}
#endif
`

// currentOSHelper - "текущая_ос" (встроенная функция, ir/type.go, Целое,
// значения - индексы в StandardEnums["ОС"], internal/semantic/types.go, тот
// же принцип, что и СигналОС/СетевойПротокол) - целевая платформа СБОРКИ
// (не хоста, на котором в моменте запущен сам `cc` - кросс-компиляция
// возможна) известна уже на этапе компиляции через стандартные
// предопределённые макросы препроцессора C, поэтому это просто константа,
// не настоящий рантайм-запрос ОС - ноль накладных расходов. Без
// зависимостей, эмитируется под usesCurrentOS, без panicPrototypes.
const currentOSHelper = `#if defined(_WIN32)
static const long long rech_current_os = 1;
#elif defined(__APPLE__)
static const long long rech_current_os = 2;
#else
static const long long rech_current_os = 0;
#endif
`

// rechSignHelper - "знак" - три исхода (-1/0/1), не copysign (<math.h> -
// только знак БИТА, не различает +0.0 от положительного числа и не даёт
// отдельного 0 вовсе).
const rechSignHelper = `static long long rech_sign(double v) {
    if (v > 0) {
        return 1;
    }
    if (v < 0) {
        return -1;
    }
    return 0;
}
`

// rechIntMinMaxHelper - "наименьшее"/"наибольшее" - целочисленные версии
// "минимум"/"максимум" (fmin/fmax из <math.h> над Действительное, 53-битная
// mantissa - теряют точность у Целое за её пределами).
const rechIntMinMaxHelper = `static long long rech_min_int(long long a, long long b) {
    return a < b ? a : b;
}

static long long rech_max_int(long long a, long long b) {
    return a > b ? a : b;
}
`

// rechClampHelper - "ограничить(значение, минимум, максимум)".
const rechClampHelper = `static double rech_clamp(double v, double lo, double hi) {
    if (v < lo) {
        return lo;
    }
    if (v > hi) {
        return hi;
    }
    return v;
}
`

// rechIntPowHelper - "степень_целого" - быстрое возведение в степень, не
// pow() из <math.h> (та работает над Действительное, теряя точность у
// больших Целое) - та же реализация/семантика (exp < 0 - 0), что и intPow
// (internal/interp/builtins.go).
const rechIntPowHelper = `static long long rech_int_pow(long long base, long long exp) {
    if (exp < 0) {
        return 0;
    }
    long long result = 1;
    while (exp > 0) {
        if (exp & 1) {
            result *= base;
        }
        base *= base;
        exp >>= 1;
    }
    return result;
}
`

// intWidthHelperSpec - C-тип и (для знаковых) минимальное представимое
// значение конкретной ширины rech_int_div<N>/rech_int_mod<N>/
// rech_uint_div<N>/rech_uint_mod<N> (см. intDivModHelperCode). min пустой у
// беззнаковых - у них нет случая переполнения при делении вовсе (см. ниже).
type intWidthHelperSpec struct {
	bits  int
	cType string
	min   string
}

var signedDivModWidths = []intWidthHelperSpec{
	{8, "int8_t", "INT8_MIN"},
	{16, "int16_t", "INT16_MIN"},
	{32, "int32_t", "INT32_MIN"},
	{64, "int64_t", "INT64_MIN"},
}

var unsignedDivModWidths = []intWidthHelperSpec{
	{8, "uint8_t", ""},
	{16, "uint16_t", ""},
	{32, "uint32_t", ""},
	{64, "uint64_t", ""},
}

// intDivModHelperCode строит текст ТОЛЬКО реально использованных (см. u,
// ir_generator.go.intDivModUsage) rech_int_div<N>/rech_int_mod<N>
// (signed=true) или rech_uint_div<N>/rech_uint_mod<N> (signed=false) -
// настоящий C-тип своей ширины на входе/выходе (int8_t/.../uint64_t), не
// общий "продвинуть до 64 бит и усечь обратно". Оба - с проверкой делителя
// на ноль (без него UB в C - обычно SIGFPE, а не понятная ошибка) -
// rech_panic: деление на ноль - ошибка программы, как выход за границы.
//
// Знаковое деление/остаток дополнительно проверяет "a == MIN && b == -1" -
// единственный случай, где ЗНАКОВОЕ деление целочисленного типа - тоже UB в
// C (частное не умещается в тип, даже если делитель не 0 - на x86 та же
// инструкция idiv может упасть по SIGFPE, хотя остаток от такого деления
// математически всегда 0 и прекрасно умещается). Явная проверка возвращает
// тот же результат, что естественным путём даёт two's-complement
// переполнение (и то же, что уже делает interp - см.
// internal/interp/widthints.go.wrapFixedWidth): деление - само MIN,
// остаток - 0. У беззнаковых такого случая нет вовсе - деление/остаток без
// знака никогда не переполняет.
func intDivModHelperCode(u intDivModUsage, signed bool) string {
	widths := unsignedDivModWidths
	prefix := "uint"
	if signed {
		widths = signedDivModWidths
		prefix = "int"
	}
	var sb strings.Builder
	for _, w := range widths {
		if u.wants(false, w.bits) {
			sb.WriteString(intDivHelperText(prefix, w))
		}
		if u.wants(true, w.bits) {
			sb.WriteString(intModHelperText(prefix, w))
		}
	}
	return sb.String()
}

// divZeroPanicC - паника "ДелениеНаНоль" в div/mod-хелперах ниже.
var divZeroPanicC = panicCallC(rtmsg.PanicDivisionByZero, `"`+escapeCString(rtmsg.DivisionByZero)+`"`)

func intDivHelperText(prefix string, w intWidthHelperSpec) string {
	if w.min == "" {
		return fmt.Sprintf(`static %[1]s rech_%[2]s_div%[3]d(%[1]s a, %[1]s b) {
    if (b == 0) {
        %[6]s;
    }
    return a / b;
}
`, w.cType, prefix, w.bits, rtmsg.DivisionByZero, "", divZeroPanicC)
	}
	return fmt.Sprintf(`static %[1]s rech_%[2]s_div%[3]d(%[1]s a, %[1]s b) {
    if (b == 0) {
        %[6]s;
    }
    if (a == %[5]s && b == -1) {
        return %[5]s;
    }
    return a / b;
}
`, w.cType, prefix, w.bits, rtmsg.DivisionByZero, w.min, divZeroPanicC)
}

func intModHelperText(prefix string, w intWidthHelperSpec) string {
	if w.min == "" {
		return fmt.Sprintf(`static %[1]s rech_%[2]s_mod%[3]d(%[1]s a, %[1]s b) {
    if (b == 0) {
        %[6]s;
    }
    return a %% b;
}
`, w.cType, prefix, w.bits, rtmsg.DivisionByZero, "", divZeroPanicC)
	}
	return fmt.Sprintf(`static %[1]s rech_%[2]s_mod%[3]d(%[1]s a, %[1]s b) {
    if (b == 0) {
        %[6]s;
    }
    if (a == %[5]s && b == -1) {
        return 0;
    }
    return a %% b;
}
`, w.cType, prefix, w.bits, rtmsg.DivisionByZero, w.min, divZeroPanicC)
}

// readHelpers - прочитать_строку/прочитать_целое/прочитать_число (шаг 8, без
// FFI - стандартный ввод есть у любой программы). rech_read_line
// намеренно не использует POSIX-only getline (шаг 8 явно требует
// кроссплатформенности) - растущий буфer поверх обычного
// fgets, доступного в любом C. Каждый вызов возвращает новый malloc'нутый
// буфер (как rech_str_concat) - статический/переиспользуемый буфер был бы
// багом: две переменные, каждая из своего вызова прочитать_строку, не
// должны делить память. rech_read_int/rech_read_float построены поверх
// rech_read_line - разбирают ровно всю строку (strtoll/strtod плюс
// проверка, что *end == '\0', как и в других местах разбора чисел) и
// паникуют с сообщением, включающим то, что реально ввёл пользователь -
// формат сообщения (буквальные "\"%%s\"") должен совпадать с
// rtmsg.ReadIntFormat/ReadFloatFormat (интерпретатор строит то же
// сообщение через fmt.Sprintf с тем же шаблоном - см. internal/interp).
var readHelpers = fmt.Sprintf(`static char *rech_read_line(void) {
    int ok = 0;
    char *line = rech_file_read_line(stdin, &ok);
    if (!ok) {
        rech_error_as(RECH_ERR_FILE, "%s");
    }
    return line;
}

// rech_trim_line обрезает пробелы/табы с обоих концов line на месте -
// ровно тот же набор символов, что и strings.Trim(line, " \t") на стороне
// интерпретатора (internal/interp), чтобы "  42  " разбиралось одинаково в
// обоих путях (strtoll/strtod сами пропускают ведущие пробелы, но не
// завершающие - без этой обрезки "42 " с одним путём разошлось бы с другим).
static char *rech_trim_line(char *line) {
    while (*line == ' ' || *line == '\t') {
        line++;
    }
    size_t len = strlen(line);
    while (len > 0 && (line[len - 1] == ' ' || line[len - 1] == '\t')) {
        line[--len] = '\0';
    }
    return line;
}

static long long rech_read_int(void) {
    char *line = rech_trim_line(rech_read_line());
    char *end;
    long long v = strtoll(line, &end, 10);
    if (end == line || *end != '\0') {
        char msg[256];
        snprintf(msg, sizeof(msg), "прочитать_целое: \"%%s\" не является целым числом", line);
        rech_error_as(RECH_ERR_PARSE, msg);
    }
    return v;
}

static double rech_read_float(void) {
    char *line = rech_trim_line(rech_read_line());
    char *end;
    double v = strtod(line, &end);
    if (end == line || *end != '\0') {
        char msg[256];
        snprintf(msg, sizeof(msg), "прочитать_число: \"%%s\" не является числом", line);
        rech_error_as(RECH_ERR_PARSE, msg);
    }
    return v;
}
`, rtmsg.ReadEOF)

// fileHelpers - открыть*/прочитать/записать/закрыть и построчное чтение
// для "для X в Y" (шаг 8, файловый ввод-вывод). rech_file_t - всегда
// "FILE *" (не int/HANDLE, как в первом срезе этой фичи) - стандартный C
// stdio уже даёт буферизованное чтение/запись и построчный fgets
// одинаково на всех платформах, поэтому единственное, что реально
// расходится по платформе - сам ОТКРЫТИЕ файла: Rech "Строка" - UTF-8, а
// обычный узкий fopen на Windows интерпретирует путь через активную
// ANSI-кодовую страницу процесса (та же причина, по которой mingw
// gcc/ld ломают кириллицу в аргументах командной строки, см.
// internal/compiler.compileProgram) - значит нужен _wfopen с путём,
// перекодированным в UTF-16 (windows.h - тут только за
// MultiByteToWideChar, не за HANDLE/CreateFileW, как раньше). Сообщение
// об ошибке открытия строится в самом C-коде (snprintf с настоящими op/
// путём), должно совпадать байт-в-байт с rtmsg.OpenFailedFormat (см.
// internal/interp/builtins.go).
var fileHelpers = fmt.Sprintf(`typedef FILE *rech_file_t;

#ifdef _WIN32
static wchar_t *rech_utf8_to_wide(const char *s) {
    int wlen = MultiByteToWideChar(CP_UTF8, 0, s, -1, NULL, 0);
    wchar_t *w = malloc((size_t)wlen * sizeof(wchar_t));
    MultiByteToWideChar(CP_UTF8, 0, s, -1, w, wlen);
    return w;
}
#endif

static rech_file_t rech_open_mode(const char *path, const char *mode, const wchar_t *wmode, const char *op) {
#ifdef _WIN32
    wchar_t *wpath = rech_utf8_to_wide(path);
    FILE *f = _wfopen(wpath, wmode);
    free(wpath);
#else
    FILE *f = fopen(path, mode);
#endif
    if (!f) {
        char msg[512];
        snprintf(msg, sizeof(msg), "%%s: не удалось открыть файл \"%%s\"", op, path);
        rech_error_as(RECH_ERR_FILE, msg);
    }
    return f;
}

static rech_file_t rech_open(const char *path) {
    return rech_open_mode(path, "rb", L"rb", "открыть");
}

static rech_file_t rech_open_write(const char *path) {
    return rech_open_mode(path, "wb", L"wb", "открыть_для_записи");
}

static rech_file_t rech_open_append(const char *path) {
    return rech_open_mode(path, "ab", L"ab", "открыть_для_дозаписи");
}

// rech_read - "прочитать(файл, максимум)": до max байт, кусок кончается
// целым символом - оборванный хвост откладывается до следующего чтения
// (rech_pend_*, strutil.TextCode); если первый же символ длиннее max, он
// дочитывается целиком.
static char *rech_read(rech_file_t f, long long max) {
    if (max <= 0) {
        rech_panic_arg("%[1]s");
    }
    unsigned char *buf = malloc((size_t)max + 4);
    size_t n = 0;
    int c;
    while (n < (size_t)max && (c = rech_pend_next(f)) != -1) {
        buf[n++] = (unsigned char)c;
    }
    n += fread(buf + n, 1, (size_t)max - n, f);
    if (n == 0 && ferror(f)) {
        rech_error_as(RECH_ERR_FILE, "%[2]s");
    }
    size_t tail = rech_utf8_incomplete_tail(buf, n);
    if (tail > 0 && !feof(f)) {
        if (tail == n) {
            while (rech_utf8_seq(buf, n) == -1 && (c = getc(f)) != EOF) {
                buf[n++] = (unsigned char)c;
            }
        } else {
            rech_pend_put(f, buf + n - tail, (int)tail);
            n -= tail;
        }
    }
    return rech_text_take((char *)buf, n);
}

static void rech_write(rech_file_t f, const char *s) {
    size_t len = strlen(s);
    if (fwrite(s, 1, len, f) != len) {
        rech_error_as(RECH_ERR_FILE, "%[3]s");
    }
}

static void rech_close(rech_file_t f) {
    rech_pend_drop(f);
    fclose(f);
}

// rech_read_line_from_file - "для <строка> в <Файл>". *ok == false -
// настоящий конец файла (ничего не прочитано вообще), а не просто пустая
// строка - пустая строка файла ("\n" сам по себе) - это *ok == true с
// buf == "", *ok различает их именно затем, что пустая Строка сама по себе
// не годится как признак конца файла (в отличие от "прочитать" выше, где
// пустая Строка - это и есть достаточный признак EOF, потому что при
// max > 0 обычное чтение никогда не возвращает "" иначе). Последняя строка
// файла без завершающего "\n" всё равно возвращается один раз
// (*ok == true) - цикл увидит конец файла только на СЛЕДУЮЩЕЙ попытке.
static char *rech_read_line_from_file(rech_file_t f, bool *ok) {
    int got = 0;
    char *line = rech_file_read_line(f, &got);
    *ok = got;
    return line;
}

// rech_read_whole_file/rech_write_file/rech_append_file - высокоуровневые
// обёртки без ручного открыть/прочитать(-в цикле)/закрыть (шаг 8) -
// открывают, делают ровно одну операцию на весь файл, закрывают.
// rech_write_whole_file - общий хвост записи/дозаписи, отличаются только
// режимом открытия (как rech_open/rech_open_write/rech_open_append выше).
static char *rech_read_whole_file(const char *path) {
    rech_file_t f = rech_open_mode(path, "rb", L"rb", "прочитать_файл");
    // Растущий буфер вместо fseek(SEEK_END)+ftell - см. package doc
    // rech_read_whole_file_bytes (bytesio.go) про найденный баг с virtual-
    // файлами ("/proc/<pid>/maps" и подобные).
    size_t cap = 4096, len = 0;
    char *buf = malloc(cap);
    for (;;) {
        if (len + 1 >= cap) {
            cap *= 2;
            buf = realloc(buf, cap);
        }
        size_t n = fread(buf + len, 1, cap - len - 1, f);
        len += n;
        if (n == 0) {
            break;
        }
    }
    if (ferror(f)) {
        rech_error_as(RECH_ERR_FILE, "%[2]s");
    }
    fclose(f);
    return rech_text_take(buf, len);
}

static void rech_write_whole_file(const char *path, const char *content, const char *mode, const wchar_t *wmode, const char *op) {
    rech_file_t f = rech_open_mode(path, mode, wmode, op);
    rech_write(f, content);
    fclose(f);
}

static void rech_write_file(const char *path, const char *content) {
    rech_write_whole_file(path, content, "wb", L"wb", "записать_в_файл");
}

static void rech_append_file(const char *path, const char *content) {
    rech_write_whole_file(path, content, "ab", L"ab", "дописать_в_файл");
}
`, rtmsg.ReadInvalidMax, rtmsg.ReadIOFailed, rtmsg.WriteIOFailed)

// socketHelpers - сетевые примитивы: TCP-сервер (rech_listen_tcp +
// rech_accept), UDP-сервер (rech_listen_udp - bind без connect/listen,
// дальше recvfrom/sendto - см. udpDatagramHelpers), TCP/UDP-клиент
// (rech_connect_tcp/rech_connect_udp - для UDP через connect() на
// datagram-сокете, что фиксирует адрес получателя и позволяет дальше
// использовать один и тот же send/recv, что и у TCP), rech_send/rech_recv/
// rech_close_socket. rech_network_node - единая точка входа
// ("сетевой_узел(режим, хост, порт)"): host[0] == '\0' решает "слушать"
// вместо "подключиться", mode - индекс СетевойПротокол (0=tcp/1=udp) - какой из четырёх
// вариантов. rech_socket_t - int на POSIX, SOCKET на Windows (оба -
// непрозрачные дескрипторы, как rech_file_t выше, только другого
// системного API).
// rechSocketTypedef - typedef rech_socket_t/RECH_INVALID_SOCKET - ОТДЕЛЬНО
// от остального socketTypeAndConnectCode (которое ссылается на этот тип,
// но само эмитируется намного позже, вперемешку с rech_accept - см.
// ir_generator.go, appendCodeIf(prog.UsesSockets...)) и эмитируется РАНЬШЕ
// nullablesCode (nullable.go) - тем же принципом, что и dbHandleTypedefCode
// (db.go): "?Сокет" ("принять" теперь возвращает nullable) несёт
// rech_socket_t как элемент своей обёртки (nullableCollectionCCode,
// elemC), значит rech_socket_t обязан существовать РАНЬШЕ первого
// упоминания "?Сокет", а rech_accept (использует ОБЁРТКУ "?Сокет") -
// заведомо позже самой обёртки. Три уровня зависимости в ряд (rech_socket_t
// -> обёртка "?Сокет" -> rech_accept), поэтому именно typedef выделен в
// свой самый ранний, самостоятельный кусок, а не весь socketTypeAndConnectCode.
//
// Эмитируется БЕЗУСЛОВНО (ir_generator.go зовёт её не через
// appendCodeIf(ctx.usesSockets, ...), как остальной сетевой рантайм, а
// всегда) - НАЙДЕННЫЙ БАГ: "?Сокет" (nullable-обёртка "принять") попадает
// в prog.Nullables БЕЗУСЛОВНО для ЛЮБОЙ программы (internal/semantic/
// analyzer.go строит prog.Nullables сканом ВСЕХ когда-либо
// зарегистрированных nullable-сущностей, а не только реально
// использованных - registerNetworkFuncs регистрирует funcSig "принять"
// безусловно, тем же принципом, что и остальные builtin'ы), значит
// nullablesCode всегда пытается эмитировать обёртку вокруг rech_socket_t,
// даже для программы, ни разу не тронувшей сети. "?Строка" (тот же
// безусловный принцип регистрации у "получить_переменную_окружения",
// registerEnvFuncs) с этим никогда не сталкивалась - "Строка" (const
// char *) не нуждается в собственном typedef, а rech_socket_t раньше
// был условным - настоящий cc падал "unknown type name rech_socket_t" на
// любой программе без единого сетевого вызова. Поэтому typedef здесь
// (в отличие от остального socketTypeAndConnectCode) самодостаточен - сам
// несёт свой #include <winsock2.h> на Windows (SOCKET нужен уже здесь, а
// не только там, где winsock2.h подключается условно, ниже).
//
// rech_net_init - Winsock требует WSAStartup до первого socket()/
// getaddrinfo() в процессе, иначе оба падают с WSANOTINITIALISED. Зовётся
// в начале каждой функции, создающей сокет или разрешающей адрес;
// повторные вызовы ничего не делают. На POSIX - пустая.
const rechSocketTypedef = `#ifdef _WIN32
#include <winsock2.h>
typedef SOCKET rech_socket_t;
#define RECH_INVALID_SOCKET INVALID_SOCKET
static inline void rech_net_init(void) {
    static volatile LONG done = 0;
    if (InterlockedCompareExchange(&done, 1, 0) == 0) {
        WSADATA wsa;
        WSAStartup(MAKEWORD(2, 2), &wsa);
    }
}
#else
typedef int rech_socket_t;
#define RECH_INVALID_SOCKET (-1)
static inline void rech_net_init(void) {}
#endif

`

// socketTypeAndConnectCode - слушать(tcp/udp)/подключиться(tcp/udp)/
// rech_network_node - ОБЩАЯ часть между socketHelpers (обычная программа)
// и socketHelpersTLS (программа с "слушать_tcp_защищённо", tls.go) -
// установление соединения не зависит от TLS вообще (TLS оборачивает уже
// готовый TCP-сокет ПОСЛЕ rech_accept, см. package doc tls.go) - только
// rech_accept/rech_send/rech_recv/rech_close_socket ниже (plainSocketOpsCode)
// различаются между двумя вариантами.
//
// "signal(SIGPIPE, SIG_IGN)" (только POSIX - на Windows SIGPIPE не
// существует вовсе, Winsock просто возвращает SOCKET_ERROR) - без него
// запись ("отправить"/"отправить_http_ответ") в сокет, который ПИР уже
// закрыл (например, HTTP keep-alive соединение, где клиент отключился
// между запросами - examples/проекты/http_сервер) убивает ВЕСЬ процесс
// СРАЗУ (POSIX-умолчание для SIGPIPE - завершение процесса, не просто
// ошибка вызова) - живая находка ("HTTP keep-alive"):
// сервер падал молча, без единой строчки паники, при закрытии клиентом
// keep-alive-соединения. SIGPIPE - ГЛОБАЛЬНАЯ, на весь процесс, настройка
// (не per-сокет) - одного вызова где угодно ДО первой отправки достаточно
// на всю программу, поэтому он просто идемпотентно продублирован в каждой
// функции создания сокета (тем же приёмом, что и rech_shutdown_requested,
// shutdown.go - переустановка того же значения не накапливается и не
// вредит). rech_socket_t сам по себе - см.
// rechSocketTypedef выше, эмитируется отдельно и раньше.
var socketTypeAndConnectCode = fmt.Sprintf(`static rech_socket_t rech_listen_tcp(long long port) {
    rech_net_init();
#ifndef _WIN32
    signal(SIGPIPE, SIG_IGN);
#endif
    rech_socket_t s = socket(AF_INET, SOCK_STREAM, 0);
    if (s == RECH_INVALID_SOCKET) {
        rech_error_as(RECH_ERR_NETWORK, "%[1]s");
    }
    int yes = 1;
    setsockopt(s, SOL_SOCKET, SO_REUSEADDR, (const char *)&yes, sizeof(yes));
    struct sockaddr_in addr;
    memset(&addr, 0, sizeof(addr));
    addr.sin_family = AF_INET;
    addr.sin_addr.s_addr = INADDR_ANY;
    addr.sin_port = htons((unsigned short)port);
    if (bind(s, (struct sockaddr *)&addr, sizeof(addr)) != 0) {
        rech_error_as(RECH_ERR_NETWORK, "%[2]s");
    }
    if (listen(s, SOMAXCONN) != 0) {
        rech_error_as(RECH_ERR_NETWORK, "%[3]s");
    }
    return s;
}

// rech_set_timeout - "установить_таймаут(сокет, миллисекунды)" - SO_RCVTIMEO
// (Windows принимает миллисекунды напрямую как DWORD, POSIX - struct
// timeval) - СТОЯЩАЯ (не разовая) настройка сокета, действует на КАЖДЫЙ
// следующий "получить"/"принять_http" (через rech_socket_read_raw - её
// TLS-осведомлённая версия, tls.go, тоже в конце концов читает тем же
// системным recv()/сокетом, таймаут не обходит TLS) и, на слушающем
// Сокете, на "принять" (rech_accept ниже/tls.go - ядро применяет
// SO_RCVTIMEO слушающего сокета и к accept(), не только к recv()) - ноль
// или отрицательное значение снимает таймаут (сокет снова блокируется
// бессрочно). Один и тот же вызов работает на обоих вариантах rech_accept
// (с TLS и без) - сам таймаут ниже уровня TLS, на голом сокете.
static void rech_set_timeout(rech_socket_t s, long long ms) {
#ifdef _WIN32
    DWORD tv = (DWORD)(ms > 0 ? ms : 0);
    setsockopt(s, SOL_SOCKET, SO_RCVTIMEO, (const char *)&tv, sizeof(tv));
#else
    struct timeval tv;
    tv.tv_sec = ms > 0 ? ms / 1000 : 0;
    tv.tv_usec = ms > 0 ? (ms %% 1000) * 1000 : 0;
    setsockopt(s, SOL_SOCKET, SO_RCVTIMEO, &tv, sizeof(tv));
#endif
}

// rech_listen_udp - bind БЕЗ listen()/connect() (UDP не различает
// "клиент"/"сервер" на уровне протокола, у datagram-сокета нет
// соединения вообще) - готовит сокет для recvfrom/sendto с адресом
// ПРОИЗВОЛЬНОГО отправителя (см. udpDatagramHelpers) вместо
// rech_connect_udp ниже, который фиксирует ОДНОГО адресата через connect().
static rech_socket_t rech_listen_udp(long long port) {
    rech_net_init();
#ifndef _WIN32
    signal(SIGPIPE, SIG_IGN);
#endif
    rech_socket_t s = socket(AF_INET, SOCK_DGRAM, 0);
    if (s == RECH_INVALID_SOCKET) {
        rech_error_as(RECH_ERR_NETWORK, "%[1]s");
    }
    int yes = 1;
    setsockopt(s, SOL_SOCKET, SO_REUSEADDR, (const char *)&yes, sizeof(yes));
    struct sockaddr_in addr;
    memset(&addr, 0, sizeof(addr));
    addr.sin_family = AF_INET;
    addr.sin_addr.s_addr = INADDR_ANY;
    addr.sin_port = htons((unsigned short)port);
    if (bind(s, (struct sockaddr *)&addr, sizeof(addr)) != 0) {
        rech_error_as(RECH_ERR_NETWORK, "%[2]s");
    }
    return s;
}

static rech_socket_t rech_connect(const char *host, long long port, int type) {
    rech_net_init();
#ifndef _WIN32
    signal(SIGPIPE, SIG_IGN);
#endif
    struct addrinfo hints, *res;
    memset(&hints, 0, sizeof(hints));
    hints.ai_family = AF_INET;
    hints.ai_socktype = type;
    char portbuf[16];
    snprintf(portbuf, sizeof(portbuf), "%%lld", port);
    if (getaddrinfo(host, portbuf, &hints, &res) != 0) {
        rech_error_as(RECH_ERR_NETWORK, "%[5]s");
    }
    rech_socket_t s = socket(res->ai_family, res->ai_socktype, res->ai_protocol);
    if (s == RECH_INVALID_SOCKET) {
        freeaddrinfo(res);
        rech_error_as(RECH_ERR_NETWORK, "%[6]s");
    }
    if (connect(s, res->ai_addr, (int)res->ai_addrlen) != 0) {
        freeaddrinfo(res);
        rech_error_as(RECH_ERR_NETWORK, "%[7]s");
    }
    freeaddrinfo(res);
    return s;
}

static rech_socket_t rech_connect_tcp(const char *host, long long port) {
    return rech_connect(host, port, SOCK_STREAM);
}

static rech_socket_t rech_connect_udp(const char *host, long long port) {
    return rech_connect(host, port, SOCK_DGRAM);
}

// rech_network_node - "сетевой_узел(режим, хост, порт)" - единая точка
// входа вместо отдельных rech_listen_tcp/rech_connect_tcp/rech_connect_udp/
// rech_listen_udp выше: host[0] == '\0' решает "слушать" (bind, для tcp -
// ещё и listen), непустой host - "подключиться" (connect). mode - индекс
// СетевойПротокол (types.go: TCP=0, UDP=1), не строка (была строкой "tcp"/
// "udp" - НАЙДЕНО по ходу examples/проекты/чат_сервер: опечатка в такой
// строке молча давала бы рантайм-панику вместо ошибки компиляции) -
// значение вне этих двух достижимо только явным целочисленным литералом
// мимо самого перечисления - паника в рантайме, не ошибка компиляции.
static rech_socket_t rech_network_node(long long mode, const char *host, long long port) {
    bool listening = host[0] == '\0';
    if (mode == 0) {
        return listening ? rech_listen_tcp(port) : rech_connect_tcp(host, port);
    }
    if (mode == 1) {
        return listening ? rech_listen_udp(port) : rech_connect_udp(host, port);
    }
    rech_panic_arg("%[11]s");
    return RECH_INVALID_SOCKET;
}
`, rtmsg.SocketCreateFailed, rtmsg.SocketBindFailed, rtmsg.SocketListenFailed, rtmsg.SocketAcceptFailed,
	rtmsg.SocketResolveFailed, rtmsg.SocketConnectCreate, rtmsg.SocketConnectFailed, rtmsg.SocketSendFailed,
	rtmsg.SocketRecvInvalidMax, rtmsg.SocketRecvFailed, rtmsg.SocketUnknownMode)

// plainSocketOpsCode - rech_accept/rech_send/rech_recv/rech_close_socket
// БЕЗ TLS - вариант, эмитируемый вместо tlsSocketOpsCode (tls.go), когда
// программа не использует "слушать_tcp_защищённо" (см. package doc
// socketTypeAndConnectCode выше и ir_generator.go, выбор socketHelpers/
// socketHelpersTLS по ctx.usesTLS).
//
// Инкремент 6/6 async/await - rech_accept/
// rech_send_raw/rech_socket_read_raw теперь КОРУТИНО-ОСВЕДОМЛЕНЫ: если
// текущий код исполняется на лёгкой корутине (rech_coro_current != NULL,
// internal/backend/cbackend/coroutine.go, Шаги 128-131), они не блокируют
// ВЕСЬ поток ОС на ожидании сети - переводят сокет в неблокирующий режим
// и уступают планировщику (rech_coro_wait_readable/writable), пока
// epoll/kqueue не сообщит о реальной готовности; тот же самый вызов из
// ОБЫЧНОГО (не корутинного) кода продолжает блокировать поток ОС как
// раньше - НЕТ отдельных "_лёгкий"-имён (решено пользователем через
// AskUserQuestion в самом начале плана - "как в C#": поведение зависит от
// контекста выполнения, не от того, какую функцию позвали). Именно это и
// даёт экономию на тысячах одновременно простаивающих соединений
// (сценарий "50-100 тыс. открытых, по большей части ждущих соединений",
// ради которого весь план и затевался) - см. examples/проекты/
// центр_уведомлений (Шаг 132). TLS-сокеты (tls.go) этим шагом НЕ
// затронуты - осознанно вне первой итерации (, Шаг
// 127, "первая итерация - только TCP"). "установить_таймаут" не
// действует, пока сокет в неблокирующем (корутинном) режиме - таймауты
// самого ожидания fd (rech_coro_wait_readable/writable) - по-прежнему
// открытый пункт (Шаг 129).
var plainSocketOpsCode = fmt.Sprintf(`static %[5]s rech_accept(rech_socket_t s) {
#ifndef _WIN32
    // accept() не берёт флаг "не блокировать" напрямую (в отличие от
    // MSG_DONTWAIT у send/recv ниже) - fcntl/O_NONBLOCK переводит сам
    // сокет; остаётся неблокирующим и для последующих вызовов ПОСЛЕ
    // этого (даже уже не на корутине) - осознанное, задокументированное
    // упрощение первой итерации, реалистичный паттерн использования
    // (один и тот же слушающий сокет из одного и того же контекста
    // раз за разом) им не задет.
    if (rech_coro_current != NULL) {
        int rech_flags = fcntl(s, F_GETFL, 0);
        fcntl(s, F_SETFL, rech_flags | O_NONBLOCK);
        for (;;) {
            rech_socket_t c = accept(s, NULL, NULL);
            if (c != RECH_INVALID_SOCKET) {
                return %[5]s_wrap(c);
            }
            if (errno == EAGAIN || errno == EWOULDBLOCK) {
                rech_coro_wait_readable(s);
                continue;
            }
            if (errno == EINTR) {
                return %[5]s_empty();
            }
            rech_error_as(RECH_ERR_NETWORK, "%[1]s");
        }
    }
#else
    // На корутине - дождаться входящего соединения через планировщик
    // (WSAPoll), тогда accept ниже не блокирует поток.
    if (rech_coro_current != NULL) {
        rech_coro_wait_readable(s);
    }
#endif
    rech_socket_t c = accept(s, NULL, NULL);
    if (c == RECH_INVALID_SOCKET) {
#ifdef _WIN32
        if (WSAGetLastError() == WSAETIMEDOUT) {
            return %[5]s_empty();
        }
#else
        // EINTR - accept() прерван доставкой сигнала (например,
        // rech_shutdown_signal_handler, shutdown.go) - настоящей ошибки нет,
        // просто соединения пока не было, тот же смысл, что у настоящего
        // таймаута (EAGAIN/EWOULDBLOCK): "принять" возвращает Ничто, цикл
        // сервера сам решает, продолжать ли ждать (пока не запрошена_
        // остановка) - именно так сигнал прерывает ожидание НЕМЕДЛЕННО, не
        // дожидаясь остатка установленного "установить_таймаут".
        if (errno == EAGAIN || errno == EWOULDBLOCK || errno == EINTR) {
            return %[5]s_empty();
        }
#endif
        rech_error_as(RECH_ERR_NETWORK, "%[1]s");
    }
    return %[5]s_wrap(c);
}

// rech_send_raw - как rech_send, но по явной длине, не strlen(data) - для
// содержимого, которое может нести нулевые байты (HTTP
// highload - бинарно-безопасный HTTP-ответ, internal/backend/cbackend/
// httpbytes.go). "rech_send" сама - тонкая обёртка над ней (len = strlen).
// MSG_DONTWAIT (POSIX, обе ветки BSD sockets - Linux и macOS) - в отличие
// от accept() не нужно менять режим самого сокета фактом вызова, флаг
// действует только на ЭТОТ вызов send() - см. package doc plainSocketOpsCode.
static void rech_send_raw(rech_socket_t s, const char *data, long long len) {
    long long sent = 0;
    while (sent < len) {
#ifndef _WIN32
        if (rech_coro_current != NULL) {
            long long n = send(s, data + sent, (int)(len - sent), MSG_DONTWAIT);
            if (n <= 0) {
                if (n < 0 && (errno == EAGAIN || errno == EWOULDBLOCK)) {
                    rech_coro_wait_writable(s);
                    continue;
                }
                rech_error_as(RECH_ERR_NETWORK, "%[2]s");
            }
            sent += n;
            continue;
        }
#else
        if (rech_coro_current != NULL) {
            rech_coro_wait_writable(s);
        }
#endif
        long long n = send(s, data + sent, (int)(len - sent), 0);
        if (n <= 0) {
            rech_error_as(RECH_ERR_NETWORK, "%[2]s");
        }
        sent += n;
    }
}

static void rech_send(rech_socket_t s, const char *data) {
    rech_send_raw(s, data, (long long)strlen(data));
}

// rech_socket_read_raw - ЕДИНСТВЕННАЯ точка настоящего чтения байт из
// потокового (TCP) сокета - и rech_recv ниже (публичная встроенная
// функция "получить"), и rech_recv_http_request (httpserver.go), и
// rech_recv_until_close (httpHelpers, HTTP-клиент "запрос") зовут ИМЕННО
// её, не recv() напрямую - иначе TLS-осведомлённая версия этой функции
// (tlsSocketOpsCode, tls.go) не покрывала бы чтение внутри "принять_http"/
// "запрос", а голый recv() там читал бы ещё зашифрованные байты TLS-
// записи вместо расшифрованного HTTP-текста (ровно так был найден баг -
// "принять_http" зависал в ожидании "\r\n\r\n", которого в шифротексте
// нет и не будет). Сигнатура/семантика возврата - как у recv() (число
// байт, 0 - собеседник закрыл соединение, отрицательное - ошибка) -
// сохранена и для корутинной ветки: настоящая ошибка (не EAGAIN)
// возвращается КАК ЕСТЬ, вызывающий код (rech_recv) уже умеет её
// обработать, дублировать эту логику здесь не нужно.
static long long rech_socket_read_raw(rech_socket_t s, char *buf, long long max) {
#ifndef _WIN32
    if (rech_coro_current != NULL) {
        for (;;) {
            long long n = recv(s, buf, (int)max, MSG_DONTWAIT);
            if (n >= 0) {
                return n;
            }
            if (errno == EAGAIN || errno == EWOULDBLOCK) {
                rech_coro_wait_readable(s);
                continue;
            }
            return n;
        }
    }
#else
    if (rech_coro_current != NULL) {
        rech_coro_wait_readable(s);
    }
#endif
    return recv(s, buf, (int)max, 0);
}

%[6]sstatic void rech_close_socket(rech_socket_t s) {
    rech_pend_drop((void *)(intptr_t)s);
#ifdef _WIN32
    closesocket(s);
#else
    close(s);
#endif
}
`, rtmsg.SocketAcceptFailed, rtmsg.SocketSendFailed, rtmsg.SocketRecvInvalidMax, rtmsg.SocketRecvFailed, mangleType("?Сокет"), recvTextCode)

// recvTextCode - rech_recv, общий для обычных и TLS-сокетов (различаются
// только rech_socket_read_raw, объявленным раньше).
var recvTextCode = fmt.Sprintf(`// rech_recv - "получить(сокет, максимум)": одно чтение до max байт, кусок
// кончается целым символом - тот же приём с отложенным хвостом, что у
// rech_read (файл), только ключ - сам сокет.
static char *rech_recv(rech_socket_t s, long long max) {
    if (max <= 0) {
        rech_panic_arg("%[1]s");
    }
    void *key = (void *)(intptr_t)s;
    unsigned char *buf = malloc((size_t)max + 4);
    long long n = 0;
    int c;
    while (n < max && (c = rech_pend_next(key)) != -1) {
        buf[n++] = (unsigned char)c;
    }
    int eof = 0;
    if (n < max) {
        long long k = rech_socket_read_raw(s, (char *)buf + n, max - n);
        if (k < 0) {
            free(buf);
            rech_error_as(RECH_ERR_NETWORK, "%[2]s");
        }
        eof = k == 0;
        n += k;
    }
    size_t tail = rech_utf8_incomplete_tail(buf, (size_t)n);
    if (tail > 0 && !eof) {
        if (tail == (size_t)n) {
            while (rech_utf8_seq(buf, (size_t)n) == -1 && n < 4 && rech_socket_read_raw(s, (char *)buf + n, 1) == 1) {
                n++;
            }
        } else {
            rech_pend_put(key, buf + n - tail, (int)tail);
            n -= (long long)tail;
        }
    }
    return rech_text_take((char *)buf, (size_t)n);
}

`, rtmsg.SocketRecvInvalidMax, rtmsg.SocketRecvFailed)

// socketHelpers - сетевые примитивы БЕЗ TLS: TCP-сервер (rech_listen_tcp +
// rech_accept), UDP-сервер (rech_listen_udp - bind без connect/listen,
// дальше recvfrom/sendto - см. udpDatagramHelpers), TCP/UDP-клиент
// (rech_connect_tcp/rech_connect_udp - для UDP через connect() на
// datagram-сокете, что фиксирует адрес получателя и позволяет дальше
// использовать один и тот же send/recv, что и у TCP), rech_send/rech_recv/
// rech_close_socket. rech_network_node - единая точка входа
// ("сетевой_узел(режим, хост, порт)"): host[0] == '\0' решает "слушать"
// вместо "подключиться", mode - индекс СетевойПротокол (0=tcp/1=udp) - какой из четырёх
// вариантов. rech_socket_t - int на POSIX, SOCKET на Windows (оба -
// непрозрачные дескрипторы, как rech_file_t выше, только другого
// системного API). См. socketHelpersTLS (tls.go) - вариант этого же текста
// для программы, использующей "слушать_tcp_защищённо".
var socketHelpers = socketTypeAndConnectCode + plainSocketOpsCode

// httpHelpers - "запрос" (шаг 9, HTTP-клиент типа curl): строит HTTP/1.1-
// запрос и парсит ответ поверх уже существующих rech_connect_tcp/rech_send/
// rech_close_socket (socketHelpers) - не отдельный сетевой механизм.
// "Запрос"/"Ответ" - фиксированные встроенные сущности (internal/semantic.
// registerHTTPEntity), их typedef уже эмитится общим циклом по
// Program.Entities раньше этого блока - здесь только ссылки на их
// mangleType/mangleField имена (вычисленные, не написанные вручную -
// исключает ошибку транслитерации). "Connection: close" в каждом запросе -
// не keep-alive: ответ читается до закрытия соединения сервером
// (rech_recv_until_close), не до предполагаемой длины - простой способ
// получить ВСЕ байты ответа целиком, не разбирая Content-Length вовсе.
// Chunked transfer encoding (сервер отвечает без Content-Length, вместо
// него "Transfer-Encoding: chunked") - РАЗБИРАЕТСЯ (HTTP
// highload пункт 4, chunked.go, rech_http_is_chunked/rech_http_dechunk) -
// поскольку rech_recv_until_close уже дочитал весь чанкованный поток
// целиком (до закрытия соединения), достаточно раскодировать его ОДНИМ
// проходом уже после приёма, не по мере чтения.
// rechDupHelper - rech_dup (копия C-строки в новый malloc-буфер) - общий
// для HTTP-клиента (httpHelpers) и HTTP-сервера (httpServerHelpers,
// httpserver.go) - эмитится один раз, когда нужен хотя бы один из них
// (usesHTTP || usesHTTPServer), см. ir_generator.go.
const rechDupHelper = `static char *rech_dup(const char *s) {
    size_t len = strlen(s);
    char *out = malloc(len + 1);
    memcpy(out, s, len + 1);
    return out;
}

`

var httpHelpers = fmt.Sprintf(`static char *rech_recv_until_close(rech_socket_t s, size_t *out_len) {
    size_t cap = 4096, len = 0;
    char *buf = malloc(cap);
    for (;;) {
        if (len + 1 >= cap) {
            cap *= 2;
            buf = realloc(buf, cap);
        }
        rech_socket_clear_error();
        long long n = rech_socket_read_raw(s, buf + len, (long long)(cap - len - 1));
        if (n < 0) {
            free(buf);
            rech_error_as(RECH_ERR_NETWORK, rech_socket_timed_out() ? "%[12]s" : "%[10]s");
        }
        if (n == 0) {
            break;
        }
        len += (size_t)n;
    }
    buf[len] = '\0';
    *out_len = len;
    return buf;
}

static rech_socket_t rech_http_open(%[8]s req) {
 // "https://" в начале "адреса" - TLS (HTTP highload
    // пункт 5); "http://" - тот же принцип для симметрии/явности, хотя
    // поведение и без него не меняется (обычное соединение) - обе схемы
    // отрезаются перед подключением/заголовком "Host:", реальный TCP-хост
    // ("адрес") никогда сам не несёт схему. Известное упрощение - схема
    // определяется ЛИТЕРАЛЬНЫМ вызовом strncmp во время выполнения, не на
    // этапе компиляции (адрес - обычная Строка, не литерал) - именно
    // поэтому "запрос" безусловно тянет TLS-осведомлённый socketHelpersTLS
    // (builtins_shared.go, usesTLS), даже если конкретный вызов окажется
    // обычным http.
    static const char https_prefix[] = "https://";
    static const char http_prefix[] = "http://";
    int is_https = strncmp(req.%[3]s, https_prefix, sizeof(https_prefix) - 1) == 0;
    const char *host = req.%[3]s;
    if (is_https) {
        host += sizeof(https_prefix) - 1;
    } else if (strncmp(host, http_prefix, sizeof(http_prefix) - 1) == 0) {
        host += sizeof(http_prefix) - 1;
    }
    rech_socket_t s = is_https ? rech_connect_tcp_tls(host, req.%[5]s, req.%[11]s) : rech_connect_tcp_timeout(host, req.%[5]s, req.%[11]s);
    size_t body_len = strlen(req.%[6]s);
    const char *hdr_sep = req.%[4]s[0] ? "\r\n" : "";
    int need = snprintf(NULL, 0, "%%s %%s HTTP/1.1\r\nHost: %%s\r\n%%s%%sConnection: close\r\nContent-Length: %%lld\r\n\r\n",
        req.%[1]s, req.%[2]s, host, req.%[4]s, hdr_sep, (long long)body_len);
    char *head = malloc((size_t)need + 1);
    snprintf(head, (size_t)need + 1, "%%s %%s HTTP/1.1\r\nHost: %%s\r\n%%s%%sConnection: close\r\nContent-Length: %%lld\r\n\r\n",
        req.%[1]s, req.%[2]s, host, req.%[4]s, hdr_sep, (long long)body_len);
    char *full = malloc((size_t)need + body_len + 1);
    memcpy(full, head, (size_t)need);
    memcpy(full + need, req.%[6]s, body_len);
    full[need + body_len] = '\0';
    free(head);
    rech_send(s, full);
    free(full);

    return s;
}

static %[7]s rech_http_request(%[8]s req) {
    rech_socket_t s = rech_http_open(req);
    size_t raw_len = 0;
    char *raw = rech_recv_until_close(s, &raw_len);
    rech_close_socket(s);

    %[7]s resp;
    long long code = 0;
    const char *sp1 = strchr(raw, ' ');
    if (sp1) {
        code = strtoll(sp1 + 1, NULL, 10);
    }
    resp.%[9]s = code;
    const char *body_sep = strstr(raw, "\r\n\r\n");
    if (body_sep) {
        size_t header_len = (size_t)(body_sep - raw);
        char *headers = malloc(header_len + 1);
        memcpy(headers, raw, header_len);
        resp.%[4]s = rech_text_take(headers, header_len);
        if (rech_http_is_chunked(raw, body_sep)) {
            resp.%[6]s = rech_http_dechunk(body_sep + 4);
        } else {
            size_t body_len = raw_len - (size_t)(body_sep + 4 - raw);
            char *body = malloc(body_len + 1);
            memcpy(body, body_sep + 4, body_len);
            resp.%[6]s = rech_text_take(body, body_len);
        }
    } else {
        resp.%[4]s = rech_dup("");
        resp.%[6]s = rech_dup("");
    }
    free(raw);
    return resp;
}
`, mangleField("метод"), mangleField("путь"), mangleField("адрес"), mangleField("заголовки"),
	mangleField("порт"), mangleField("тело"), mangleType("Ответ"), mangleType("Запрос"),
	mangleField("код"), rtmsg.HTTPRecvFailed, mangleField("таймаут_мс"), rtmsg.HTTPTimedOut)
