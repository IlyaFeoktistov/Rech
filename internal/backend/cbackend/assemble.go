package cbackend

import (
	"fmt"
	"strings"

	"github.com/IlyaFeoktistov/Rech/internal/backend/cbackend/runtime/bytesio"
	"github.com/IlyaFeoktistov/Rech/internal/backend/cbackend/runtime/color"
	"github.com/IlyaFeoktistov/Rech/internal/backend/cbackend/runtime/concurrency"
	"github.com/IlyaFeoktistov/Rech/internal/backend/cbackend/runtime/console"
	"github.com/IlyaFeoktistov/Rech/internal/backend/cbackend/runtime/cookies"
	"github.com/IlyaFeoktistov/Rech/internal/backend/cbackend/runtime/crypto"
	"github.com/IlyaFeoktistov/Rech/internal/backend/cbackend/runtime/datetime"
	"github.com/IlyaFeoktistov/Rech/internal/backend/cbackend/runtime/http2"
	"github.com/IlyaFeoktistov/Rech/internal/backend/cbackend/runtime/httpbytes"
	"github.com/IlyaFeoktistov/Rech/internal/backend/cbackend/runtime/httpserver"
	"github.com/IlyaFeoktistov/Rech/internal/backend/cbackend/runtime/httpwire"
	"github.com/IlyaFeoktistov/Rech/internal/backend/cbackend/runtime/image"
	"github.com/IlyaFeoktistov/Rech/internal/backend/cbackend/runtime/keyboard"
	"github.com/IlyaFeoktistov/Rech/internal/backend/cbackend/runtime/multipart"
	"github.com/IlyaFeoktistov/Rech/internal/backend/cbackend/runtime/numbase"
	"github.com/IlyaFeoktistov/Rech/internal/backend/cbackend/runtime/options"
	"github.com/IlyaFeoktistov/Rech/internal/backend/cbackend/runtime/process"
	"github.com/IlyaFeoktistov/Rech/internal/backend/cbackend/runtime/procmem"
	"github.com/IlyaFeoktistov/Rech/internal/backend/cbackend/runtime/procregs"
	"github.com/IlyaFeoktistov/Rech/internal/backend/cbackend/runtime/regex"
	"github.com/IlyaFeoktistov/Rech/internal/backend/cbackend/runtime/signals"
	"github.com/IlyaFeoktistov/Rech/internal/backend/cbackend/runtime/stringsplit"
	"github.com/IlyaFeoktistov/Rech/internal/backend/cbackend/runtime/strutil"
	"github.com/IlyaFeoktistov/Rech/internal/backend/cbackend/runtime/subprocess"
	"github.com/IlyaFeoktistov/Rech/internal/backend/cbackend/runtime/tzdata"
	"github.com/IlyaFeoktistov/Rech/internal/backend/cbackend/runtime/udp"
	"github.com/IlyaFeoktistov/Rech/internal/ir"
	"github.com/IlyaFeoktistov/Rech/internal/rtmsg"
)

// assembleSource собирает C-файл из частей p по таблице fileSections.
func assembleSource(ctx *irGenCtx, prog *ir.Program, p *cParts) (string, error) {
	var sb strings.Builder
	if err := writeSections(&sb, fileSections(ctx, prog, p)); err != nil {
		return "", err
	}
	return resolveLineMarkers(sb.String()), nil
}

// targetsSection - рантайм разбора/сериализации/рефлексии для списка
// целевых типов; пустой список - секции нет.
func targetsSection(ctx *irGenCtx, prog *ir.Program, name string, targets []ir.Type, gen func(*irGenCtx, *ir.Program, []ir.Type) (string, error), after ...string) cSection {
	return cSection{
		name:  name,
		after: after,
		when:  func() bool { return len(targets) > 0 },
		code:  func() (string, error) { return gen(ctx, prog, targets) },
		bare:  true,
	}
}

// fileSections - порядок C-файла. C требует, чтобы всё, на что ссылается
// секция, было объявлено раньше; эти зависимости перечислены в after.
func fileSections(ctx *irGenCtx, prog *ir.Program, p *cParts) []cSection {
	// Задачи, generic-коллекции и ссылочные сущности - всегда указатели на
	// C-структуру: неполного объявления "typedef struct X X;" достаточно
	// для полей, элементов коллекций, nullable-обёрток и сигнатур
	// Вызываемый, а тело структуры остаётся в своём бакете ниже.
	var taskForward, genericForward, entityForward strings.Builder
	for _, sig := range prog.Callables {
		taskType := mangleTaskType(sig.Name)
		fmt.Fprintf(&taskForward, "typedef struct %s %s;\n", taskType, taskType)
	}
	for _, g := range prog.Generics {
		fmt.Fprintf(&genericForward, "typedef struct %[1]s %[1]s;\n", mangleType(g.Name))
	}
	for _, ent := range prog.Entities {
		if ent.IsStruct || ent.IsExternStruct || ent.IsMutex || ent.IsSemaphore || ent.IsTransaction {
			continue
		}
		fmt.Fprintf(&entityForward, "typedef struct %[1]s %[1]s;\n", entityCName(ctx, ent.Name))
	}

	hasReflectAnyList := false
	for _, g := range prog.Generics {
		if g.Name == reflectAnyListType {
			hasReflectAnyList = true
			break
		}
	}
	hasReflectAnyField := false
	for _, n := range prog.Nullables {
		if n.Name == ir.NullableType(ir.TypeAny).Entity {
			hasReflectAnyField = true
			break
		}
	}
	byteListC := mangleType(byteListType)

	return []cSection{
		{name: "includes", bare: true, code: text(func() string {
			var b strings.Builder
			writeIncludes(&b, ctx, prog)
			return b.String()
		})},
		// RECH_THREAD_LOCAL - для стека вызовов и рантайма исключений.
		{name: "threadLocal", bare: true, code: lit(concurrency.ThreadLocalMacro)},
		{name: "trace", after: []string{"threadLocal"}, code: text(func() string { return traceHelperFor(ctx) })},
		{name: "consoleInit", code: lit(consoleInitHelper)},
		{name: "args", code: lit(argsGlobals)},
		// rech_cookie_string собирается через rech_str_concat.
		{name: "strConcat", when: func() bool { return ctx.usesConcat || ctx.usesCookies }, code: lit(strConcatHelper)},
		// Починка внешних байт в валидный UTF-8 - раньше любого хелпера,
		// читающего внешние данные.
		{name: "text", when: func() bool { return ctx.usesText }, code: lit(strutil.TextCode)},
		// Только прототипы rech_panic/rech_panic_as; тела - panicRuntime.
		{name: "panicProtos", bare: true, code: lit(panicPrototypes)},
		{name: "arrayIndex", after: []string{"panicProtos"}, when: func() bool { return ctx.usesArrayIndex }, code: lit(arrayIndexHelper)},
		// Корутины нужны и "дождаться", и любой сети: сетевые функции
		// уступают корутине во время ожидания.
		{name: "coroutine", after: []string{"panicProtos"}, when: func() bool { return ctx.usesCoroutines || ctx.usesSockets }, code: lit(concurrency.CoroutineRuntimeCode)},
		{name: "coroutineWindows", after: []string{"coroutine"}, when: func() bool { return ctx.usesCoroutines || ctx.usesSockets }, code: lit(concurrency.CoroutineRuntimeWindowsCode)},
		{name: "currentOS", when: func() bool { return ctx.usesCurrentOS }, code: lit(currentOSHelper)},
		{name: "floatFormat", bare: true, code: lit(floatFormatHelper)},
		// Рефлексия и БД тоже знают Десятичное.
		{name: "decimal", when: func() bool { return ctx.usesDecimal || prog.UsesReflection || prog.UsesDB }, code: lit(decimalRuntime)},
		{name: "cast", when: func() bool { return ctx.usesCast }, code: lit(castHelpers)},
		{name: "intSign", when: func() bool { return ctx.usesIntSign }, code: lit(rechSignHelper)},
		{name: "intMinMax", when: func() bool { return ctx.usesIntMinMax }, code: lit(rechIntMinMaxHelper)},
		{name: "clamp", when: func() bool { return ctx.usesClamp }, code: lit(rechClampHelper)},
		{name: "intPow", when: func() bool { return ctx.usesIntPow }, code: lit(rechIntPowHelper)},
		{name: "intDivMod", bare: true, code: text(func() string {
			return intDivModHelperCode(ctx.intDivMod, true) + intDivModHelperCode(ctx.uintDivMod, false)
		})},
		{name: "consoleInput", when: func() bool { return ctx.usesConsoleInput }, code: lit(readHelpers)},
		{name: "fileIO", when: func() bool { return ctx.usesFileIO }, code: lit(fileHelpers)},
		// rech_socket_t - всегда: "?Сокет" есть в prog.Nullables любой
		// программы. Остальной рантайм сокетов - секция sockets.
		{name: "socketTypedef", bare: true, code: lit(rechSocketTypedef)},
		// Список<Значение> хранит rech_any_t как элемент.
		{name: "reflectTypedefs", bare: true, when: func() bool { return prog.UsesReflection }, code: text(func() string {
			return reflectTypedefs + anyValueProtos(ctx) + primitiveReflectDescriptors() + nullableReflectDescriptors(prog) +
				reflectUnboxCheckHelper + "\n" + reflectUnboxCheckIfaceHelper + "\n" +
				reflectLookupHelpers + "\n" + reflectTagLookupHelper + "\n"
		})},
		// rech_db_t - раньше typedef сущности с полем "БД"; остальной
		// рантайм БД - секция db.
		{name: "dbHandleTypedef", when: func() bool { return prog.UsesDB }, code: text(func() string {
			return dbHandleTypedefCode(prog.DBPoolSize, prog.DBPoolTimeoutMs, prog.DBSQLiteBusyTimeoutMs)
		})},
		// Typedef сессии - раньше typedef сущности "HTTP2Поток" с полем
		// "HTTP2Сессия"; nghttp2-колбэки от остального рантайма не зависят.
		{name: "http2SessionTypedef", bare: true, when: func() bool { return ctx.usesHTTP2 }, code: text(func() string {
			return http2.SessionTypedefCode + http2.CallbacksCode(ctx.usesTLS)
		})},
		builderSection("taskForward", &taskForward),
		builderSection("genericForward", &genericForward),
		builderSection("entityForward", &entityForward),
		builderSection("earlyArrays", &p.earlyArrays),
		// Элемент "Список<?Целое>" хранится по значению; сущность может
		// нести nullable-поле по значению.
		builderSection("nullables", &p.nullablesCode, "genericForward", "taskForward"),
		builderSection("generics", &p.genericsCode, "nullables", "genericForward", "taskForward", "reflectTypedefs"),
		// Только если программа создаёт Список<Значение>: без него у
		// "значение.вызвать"/"тип.создать" нет ни одного валидного вызова.
		{name: "reflectDispatch", after: []string{"generics"}, when: func() bool { return prog.UsesReflection && hasReflectAnyList }, code: text(reflectDispatchHelpersCode)},
		{name: "reflectFieldByTag", after: []string{"reflectTypedefs", "nullables"}, bare: true, when: func() bool { return prog.UsesReflection }, code: text(func() string {
			s := reflectFieldIndexByTagHelperCode()
			if hasReflectAnyField {
				s += reflectGetFieldByTagHelperCode()
			}
			return s
		})},
		builderSection("typedefs", &p.typedefs, "generics", "nullables", "entityForward", "dbHandleTypedef", "http2SessionTypedef"),
		stringSection("staticDecl", p.staticDecl, "typedefs"),
		builderSection("nullablesAfterTypedefs", &p.nullablesAfterTypedefs, "typedefs"),
		// rech_accept возвращает "?Сокет" - обёртка из nullables.
		// С TLS - socketsTLS вместо sockets: те же слушать/подключиться,
		// но TLS-осведомлённые accept/send/recv/close.
		{name: "socketsTLS", after: []string{"socketTypedef", "coroutine", "nullables", "nullablesAfterTypedefs"}, bare: true, when: func() bool { return ctx.usesTLS }, code: lit(socketHelpersTLS)},
		{name: "sockets", after: []string{"socketTypedef", "coroutine", "nullables", "nullablesAfterTypedefs"}, when: func() bool { return !ctx.usesTLS && ctx.usesSockets }, code: lit(socketHelpers)},
		// rech_vtable_header/rech_T_Исключение.
		{name: "exceptions", after: []string{"threadLocal", "typedefs"}, when: func() bool { return ctx.usesExceptions }, code: text(func() string { return exceptionRuntimeCode(ctx) })},
		builderSection("callableTypedefs", &p.callableTypedefs, "taskForward", "entityForward", "typedefs"),
		builderSection("nullablesAfterCallables", &p.nullablesAfterCallables, "callableTypedefs"),
		builderSection("genericsAfterCallables", &p.genericsCodeAfterCallables, "callableTypedefs", "nullablesAfterCallables"),
		builderSection("typedefsAfterCallables", &p.typedefsAfterCallables, "callableTypedefs"),
		builderSection("zeroFuncs", &ctx.zeroFuncs, "typedefs", "typedefsAfterCallables"),
		// rech_struct_eq_... - до genericsAfterEntities: "Список<Структура>.равен"
		// зовёт сравнение элемента.
		builderSection("structEqProtos", &p.structEqProtos, "typedefs", "typedefsAfterCallables"),
		builderSection("structEqFuncs", &p.structEqFuncs, "structEqProtos"),
		// Коллекция с сущностью-элементом ждёт typedef этой сущности из
		// любой из двух групп.
		builderSection("genericsAfterEntities", &p.genericsCodeAfterEntities, "typedefs", "typedefsAfterCallables", "structEqFuncs"),
		// "ключи()"/"значения()" собирают Список<T> из любой группы коллекций.
		builderSection("toList", &p.toListCode, "generics", "genericsAfterCallables", "genericsAfterEntities"),
		builderSection("callableTypedefsAfterEntities", &p.callableTypedefsAfterEntities, "genericsAfterEntities"),
		builderSection("nullablesAfterLateCallables", &p.nullablesAfterLateCallables, "callableTypedefsAfterEntities"),
		// См. package doc index.go: нужна коллекция из любой группы и обёртка
		// "?T" элемента из любой группы.
		builderSection("indexSafeGet", &p.indexSafeGetCode, "generics", "genericsAfterCallables", "genericsAfterEntities",
			"nullables", "nullablesAfterTypedefs", "nullablesAfterCallables", "nullablesAfterLateCallables"),
		builderSection("showProtos", &p.showProtos, "genericsAfterEntities"),
		{name: "showFuncs", after: []string{"showProtos"}, when: func() bool { return ctx.usesShow && p.showFuncs.Len() > 0 }, code: text(p.showFuncs.String)},
		// rech_dup - HTTP-клиент, сервер, адрес отправителя UDP, multipart.
		{name: "dup", when: func() bool { return ctx.usesHTTP || ctx.usesHTTPServer || ctx.usesUDPDatagram || ctx.usesMultipart }, code: lit(rechDupHelper)},
		// Chunked transfer encoding - и клиенту, и серверу.
		{name: "chunked", when: func() bool { return ctx.usesHTTP || ctx.usesHTTPServer }, code: lit(httpwire.ChunkedHelpers)},
		{name: "headerLineMatches", when: func() bool { return ctx.usesHTTPHeaders || ctx.usesHTTPHeaderValues || ctx.usesHTTPServer }, code: text(httpwire.HeaderLineMatchesHelper)},
		// Запрос/Ответ передаются по значению.
		{name: "http", after: []string{"typedefs", "dup", "chunked"}, when: func() bool { return ctx.usesHTTP }, code: lit(httpHelpers)},
		{name: "httpStream", bare: true, when: func() bool { return ctx.usesHTTPStream }, code: text(func() string { return httpStreamCode(ctx) })},
		{name: "httpServer", after: []string{"typedefs", "dup", "chunked", "headerLineMatches"}, when: func() bool { return ctx.usesHTTPServer }, code: text(func() string {
			return httpserver.Helpers(prog.HTTPMaxRequestBytes,
				mangleField("метод"), mangleField("путь"), mangleField("адрес"), mangleField("заголовки"),
				mangleField("порт"), mangleField("тело"), mangleType("Запрос"), mangleType("Ответ"),
				mangleField("код"), rtmsg.HTTPServerRecvFailed, rtmsg.HTTPServerRequestTooLarge)
		})},
		// "Дейтаграмма" по значению, адрес отправителя - через rech_dup.
		{name: "udp", after: []string{"typedefs", "dup"}, when: func() bool { return ctx.usesUDPDatagram }, code: text(func() string {
			return udp.DatagramHelpers(mangleType("Дейтаграмма"), mangleField("данные"), mangleField("адрес"), mangleField("порт"))
		})},
		// Словарь<Строка, Строка> зарегистрирован принудительно
		// (internal/semantic/httpserver.go).
		{name: "queryParams", after: []string{"generics"}, when: func() bool { return ctx.usesQueryParams }, code: text(func() string {
			return httpserver.QueryParamsHelper(mangleType(httpserver.QueryParamsDictType), mangleMethod(httpserver.QueryParamsDictType, "установить"))
		})},
		// rech_bytes_wrap над Список<Байт> - общий для файлового, сетевого
		// ввода-вывода и памяти процесса, выводится один раз.
		{name: "byteListWrap", after: []string{"generics"}, when: func() bool { return ctx.usesByteListWrap || ctx.usesProcMem }, code: text(func() string { return bytesio.WrapHelper(byteListC) })},
		{name: "http2SessionOps", after: []string{"http2SessionTypedef", "typedefs", "sockets", "socketsTLS", "byteListWrap"}, bare: true, when: func() bool { return ctx.usesHTTP2 }, code: text(func() string {
			return http2.SessionOpsCode(ctx.usesTLS,
				mangleType(http2.StreamTypeC), mangleType("?Строка"), byteListC, mangleType("?Сокет"),
				escapeCString(rtmsg.HTTP2AcceptFailed), escapeCString(rtmsg.HTTP2HandshakeFailed), escapeCString(rtmsg.HTTP2DialFailed), escapeCString(rtmsg.HTTP2SessionClosed),
				mangleField(http2.StreamSessionFieldName), mangleField(http2.StreamIDFieldName),
				escapeCString(rtmsg.HTTP2OpenStreamFailed), escapeCString(rtmsg.HTTP2StreamNotFound),
				escapeCString(rtmsg.HTTP2RecvInvalidMax), escapeCString(rtmsg.HTTP2InvalidTrailerName))
		})},
		// См. package doc runtime/http2/grpc.go.
		{name: "grpc", after: []string{"http2SessionOps", "nullables", "nullablesAfterTypedefs"}, bare: true, when: func() bool { return ctx.usesGRPC }, code: text(func() string {
			return http2.GRPCSessionOpsCode(mangleType(http2.StreamTypeC), byteListC, mangleType("?"+byteListType), mangleType("?Строка"),
				mangleField(http2.StreamSessionFieldName), mangleField(http2.StreamIDFieldName),
				escapeCString(rtmsg.HTTP2OpenStreamFailed), escapeCString(rtmsg.GRPCFramingError), escapeCString(rtmsg.GRPCCompressedUnsupported),
				escapeCString(rtmsg.GRPCStatusMissing), escapeCString(rtmsg.GRPCStatusInvalid), escapeCString(rtmsg.GRPCCompressFailed))
		})},
		// usesGRPCS всегда включает usesTLS; см. package doc runtime/http2/grpcs.go.
		{name: "grpcs", after: []string{"http2SessionOps", "socketsTLS"}, bare: true, when: func() bool { return ctx.usesGRPCS }, code: text(func() string {
			return http2.GRPCSListenAndConnectCode(
				escapeCString(rtmsg.GRPCSCertLoadFailed), escapeCString(rtmsg.GRPCSClientHandshakeFailed), escapeCString(rtmsg.GRPCSALPNRejected))
		})},
		{name: "byteStringConv", after: []string{"byteListWrap"}, when: func() bool { return ctx.usesByteStringConv }, code: text(func() string { return bytesio.StringConvHelpers(byteListC) })},
		{name: "multipart", after: []string{"byteListWrap", "dup"}, when: func() bool { return ctx.usesMultipart }, code: text(func() string {
			return multipart.Helpers(byteListC, mangleType(multipart.FormPartType),
				mangleType(multipart.ResultType), mangleField("имя"), mangleField("имя_файла"), mangleField("тип_содержимого"),
				mangleField("данные"), mangleMethod(multipart.ResultType, "добавить"), rtmsg.MultipartMissingBoundary)
		})},
		// Список<Байт> и rech_file_t/rech_open_mode.
		{name: "bytesIO", after: []string{"generics", "fileIO"}, when: func() bool { return ctx.usesBytesIO }, code: text(func() string { return bytesio.IOHelpers(byteListC) })},
		// PNG/JPEG строят поле "пиксели" через rech_bytes_wrap; диспетчер
		// форматов - после обоих.
		{name: "imageCodec", after: []string{"typedefs", "byteListWrap"}, bare: true, when: func() bool { return ctx.usesImageCodec }, code: text(func() string {
			imgType := mangleType(image.EntityName)
			widthField, heightField, pixelsField := mangleField("ширина"), mangleField("высота"), mangleField("пиксели")
			return image.PNGHelpers(imgType, widthField, heightField, pixelsField, byteListC,
				escapeCString(rtmsg.PNGDecodeFailed), escapeCString(rtmsg.PNGEncodeFailed)) +
				image.JPEGHelpers(imgType, widthField, heightField, pixelsField, byteListC,
					escapeCString(rtmsg.JPEGOpenFailed), escapeCString(rtmsg.JPEGDecodeFailed),
					escapeCString(rtmsg.JPEGEncodeOpenFailed), escapeCString(rtmsg.JPEGEncodeFailed)) +
				image.DispatchHelpers(imgType, escapeCString(rtmsg.ImageCodecUnknownFormat), byteListC)
		})},
		// rech_recv_http_request/rech_http_parse_head и rech_bytes_wrap.
		{name: "httpBytes", after: []string{"generics", "byteListWrap", "httpServer"}, when: func() bool { return ctx.usesHTTPBytes }, code: text(func() string {
			return httpbytes.Helpers(mangleType(httpbytes.RequestType), mangleType(httpbytes.ResponseType),
				mangleField("адрес"), mangleField("порт"), mangleField("метод"), mangleField("путь"),
				mangleField("тело"), mangleField("заголовки"), mangleField("код"))
		})},
		{name: "mainArgs", after: []string{"generics"}, when: func() bool { return ctx.mainArgsType != "" }, code: text(func() string {
			return mainArgsHelper(mangleType(ctx.mainArgsType), mangleMethod(ctx.mainArgsType, "добавить"))
		})},
		// Список<Строка> зарегистрирован принудительно
		// (internal/semantic/stringsplit.go).
		{name: "stringSplit", after: []string{"generics", "panicProtos"}, when: func() bool { return ctx.usesStringSplit }, code: text(func() string {
			return stringsplit.Helper(mangleType(stringsplit.ResultType), mangleMethod(stringsplit.ResultType, "добавить"), rtmsg.SplitEmptySeparator)
		})},
		// Та же инстанциация Список<Строка>, что и у "разбить".
		{name: "headerValues", after: []string{"generics", "headerLineMatches"}, when: func() bool { return ctx.usesHTTPHeaderValues }, code: text(func() string {
			return httpwire.HeaderValuesHelper(mangleType(stringsplit.ResultType), mangleMethod(stringsplit.ResultType, "добавить"))
		})},
		// Список<Совпадение> - коллекция с сущностью-элементом.
		{name: "regex", after: []string{"typedefs", "genericsAfterEntities"}, when: func() bool { return ctx.usesRegex }, code: text(func() string {
			return regex.Helpers(mangleType(regex.ResultType), mangleType(regex.GroupsType), mangleMethod(regex.GroupsType, "добавить"),
				mangleType("Совпадение"), mangleField("текст"), mangleField("начало"),
				escapeCString(rtmsg.RegexInvalidPatternTemplate), mangleField("группы"), mangleMethod(regex.ResultType, "добавить"))
		})},
		{name: "timeUnits", when: func() bool { return ctx.usesTimeUnits }, code: text(timeUnitCode)},
		// ДатаВремя передаётся по значению.
		{name: "dateTime", after: []string{"typedefs"}, when: func() bool { return ctx.usesDateTime }, code: text(func() string {
			return datetime.Helpers(mangleType("ДатаВремя"), mangleField("год"), mangleField("месяц"),
				mangleField("день"), mangleField("час"), mangleField("минута"), mangleField("секунда"))
		})},
		// Чистый разбор строки, без календарной арифметики dateTime.
		{name: "dateParse", after: []string{"typedefs", "nullablesAfterTypedefs"}, when: func() bool { return ctx.usesDateParse }, code: text(func() string {
			return datetime.ParseHelpers(mangleType("ДатаВремя"),
				mangleField("год"), mangleField("месяц"), mangleField("день"),
				mangleField("час"), mangleField("минута"), mangleField("секунда"),
				mangleType("?ДатаВремя"))
		})},
		{name: "tz", after: []string{"dateTime", "nullablesAfterTypedefs"}, when: func() bool { return ctx.usesTZ }, code: text(func() string {
			return tzdata.Helpers(mangleType("ДатаВремя"),
				mangleField("год"), mangleField("месяц"), mangleField("день"),
				mangleField("час"), mangleField("минута"), mangleField("секунда"),
				mangleType("?ДатаВремя"), mangleType("?Целое"))
		})},
		{name: "dayOfWeek", after: []string{"dateTime"}, when: func() bool { return ctx.usesDayOfWeek }, code: text(func() string {
			return datetime.DayOfWeekHelper(mangleType("ДатаВремя"), mangleField("год"), mangleField("месяц"), mangleField("день"))
		})},
		{name: "humanDate", after: []string{"dateTime"}, when: func() bool { return ctx.usesHumanDate }, code: text(func() string {
			return datetime.HumanDateHelper(mangleType("ДатаВремя"))
		})},
		{name: "color", after: []string{"typedefs"}, when: func() bool { return ctx.usesColor }, code: text(func() string {
			return color.Helpers(mangleType("RGBЦвет"),
				mangleField("красный"), mangleField("зелёный"), mangleField("синий"), escapeCString(rtmsg.HexColorInvalidFormat))
		})},
		{name: "numBaseTo", when: func() bool { return ctx.usesNumBase }, code: lit(numbase.ToStringHelpers)},
		{name: "numBaseFrom", after: []string{"panicProtos"}, when: func() bool { return ctx.usesNumBase }, code: text(func() string {
			return numbase.FromStringHelpers(
				escapeCString(rtmsg.NumBaseParseFailedFormat("целое_из_hex", "%s")),
				escapeCString(rtmsg.NumBaseParseFailedFormat("целое_из_oct", "%s")),
				escapeCString(rtmsg.NumBaseParseFailedFormat("целое_из_bin", "%s")))
		})},
		{name: "sleep", when: func() bool { return ctx.usesSleep }, code: lit(process.Helpers)},
		{name: "random", when: func() bool { return ctx.usesRandom }, code: lit(crypto.RandomHelpers)},
		{name: "stringOps", after: []string{"panicProtos"}, when: func() bool { return ctx.usesStringOps }, code: lit(strutil.Helpers)},
		{name: "stringText", bare: true, when: func() bool { return ctx.usesStringText }, code: text(strutil.TextHelpers)},
		{name: "crypto", after: []string{"panicProtos"}, when: func() bool { return ctx.usesCrypto }, code: lit(crypto.Helpers)},
		// usesAES и usesSigning всегда включают usesCrypto (builtins_shared.go).
		{name: "aes", after: []string{"crypto"}, when: func() bool { return ctx.usesAES }, code: lit(crypto.AESHelpers)},
		{name: "signing", after: []string{"crypto", "panicProtos"}, when: func() bool { return ctx.usesSigning }, code: lit(crypto.SigningHelpers)},
		{name: "cookies", after: []string{"typedefs", "nullablesAfterTypedefs", "strConcat"}, when: func() bool { return ctx.usesCookies }, code: text(func() string {
			return cookies.Helpers(mangleType("?Строка"), mangleType("ОпцииКуки"),
				mangleField("путь"), mangleField("домен"), mangleField("максимальный_возраст"),
				mangleField("только_http"), mangleField("безопасный"), mangleField("тот_же_сайт"))
		})},
		{name: "env", after: []string{"nullables", "nullablesAfterTypedefs"}, when: func() bool { return ctx.usesEnv }, code: text(func() string { return process.EnvHelpers(mangleType("?Строка")) })},
		{name: "options", after: []string{"panicProtos"}, when: func() bool { return ctx.usesOptions }, code: text(func() string { return options.Helpers(escapeCString(prog.OptionsYAML)) })},
		// usesCwd всегда включает usesPanic.
		{name: "cwd", after: []string{"panicProtos"}, when: func() bool { return ctx.usesCwd }, code: text(func() string { return process.CwdHelper(escapeCString(rtmsg.CwdFailed)) })},
		{name: "httpHeaders", after: []string{"nullables", "nullablesAfterTypedefs", "headerLineMatches"}, when: func() bool { return ctx.usesHTTPHeaders }, code: text(func() string {
			return httpwire.HeaderValueHelper(mangleType("?Строка"))
		})},
		{name: "websocket", after: []string{"socketsTLS", "sockets", "httpHeaders", "byteListWrap", "nullables", "nullablesAfterTypedefs"}, bare: true, when: func() bool { return ctx.usesWebSocket }, code: text(websocketCode)},
		{name: "shutdownFlag", when: func() bool { return ctx.usesShutdownFlag }, code: lit(process.ShutdownFlagCode)},
		{name: "signals", after: []string{"panicProtos"}, when: func() bool { return ctx.usesSignals }, code: text(func() string {
			return signals.RuntimeCode(escapeCString(rtmsg.SignalUncatchable), escapeCString(rtmsg.SignalSendFailed))
		})},
		{name: "subprocess", after: []string{"typedefs", "generics"}, when: func() bool { return ctx.usesSubprocess }, code: text(func() string {
			return subprocess.RuntimeCode(mangleType("Процесс"), mangleType(stringsplit.ResultType), mangleField("pid"),
				mangleType("РезультатКоманды"), mangleField("вывод"), mangleField("ошибка"), mangleField("код_возврата"),
				escapeCString(rtmsg.ProcessSpawnFailed), escapeCString(rtmsg.SubprocessWaitFailed), escapeCString(rtmsg.CommandRunFailed))
		})},
		{name: "procMem", after: []string{"typedefs", "byteListWrap"}, when: func() bool { return ctx.usesProcMem }, code: text(func() string {
			return procmem.RuntimeCode(mangleType("Процесс"), mangleField("pid"), byteListC,
				escapeCString(rtmsg.ProcAttachFailed), escapeCString(rtmsg.ProcDetachFailed),
				escapeCString(rtmsg.ProcMemReadFailed), escapeCString(rtmsg.ProcMemWriteFailed))
		})},
		{name: "procMemFind", after: []string{"procMem", "generics"}, when: func() bool { return ctx.usesProcMemFind }, code: text(func() string {
			return procmem.FindHelper(mangleType(procmem.IntListType), mangleType("Процесс"), byteListC,
				escapeCString(rtmsg.ProcMemPatternEmpty), mangleField("pid"), mangleMethod(procmem.IntListType, "добавить"))
		})},
		{name: "procRegs", after: []string{"typedefs"}, bare: true, when: func() bool { return ctx.usesProcRegs }, code: text(func() string {
			mangledFields := make([]string, len(procregs.RegisterFieldNames))
			for i, name := range procregs.RegisterFieldNames {
				mangledFields[i] = mangleField(name)
			}
			return procregs.RuntimeCode(mangleType("Регистры"), mangleType("Процесс"), mangleField("pid"), mangledFields,
				escapeCString(rtmsg.ProcRegsReadFailed), escapeCString(rtmsg.ProcRegsWriteFailed),
				escapeCString(rtmsg.ProcBreakpointSetFailed), escapeCString(rtmsg.ProcBreakpointRemoveFailed),
				escapeCString(rtmsg.ProcResumeFailed))
		})},
		{name: "console", when: func() bool { return ctx.usesConsole }, code: text(console.RuntimeCode)},
		{name: "keyboard", when: func() bool { return ctx.usesKeyboard }, code: text(keyboard.RuntimeCode)},
		{name: "nonBlockingRead", when: func() bool { return ctx.usesNonBlockingRead }, code: text(console.NonBlockingReadRuntimeCode)},
		// Подключение/запросы/подстановка параметров - ссылаются на
		// Список<Значение> и дескрипторы примитивов. См. package doc db.go.
		{name: "db", after: []string{"dbHandleTypedef", "generics", "reflectTypedefs"}, when: func() bool { return prog.UsesDB }, code: text(func() string { return dbRuntimeCode(prog.DBBackends) })},
		{name: "dbtxSimple", after: []string{"db"}, when: func() bool { return ctx.usesDBTransaction }, code: text(func() string { return dbtxRunSimpleCode(prog.DBBackends) })},
		{name: "dbtx", after: []string{"dbtxSimple"}, when: func() bool { return ctx.usesDBTransaction }, code: text(func() string { return dbtxRuntimeCode(ctx) })},
		// Переменные модуля и прототипы функций - к этому месту объявлены
		// все типы, которые могут быть у переменной или параметра.
		stringSection("globalDecl", p.globalDecl, "typedefs", "typedefsAfterCallables", "callableTypedefsAfterEntities", "nullablesAfterLateCallables", "db"),
		builderSection("protos", &p.protos, "globalDecl", "db", "dbtx"),
		// vtables ссылаются на &rech_M_....
		builderSection("vtables", &p.vtables, "protos"),
		stringSection("staticInit", p.staticInit, "staticDecl", "protos"),
		stringSection("globalInit", p.globalInit, "globalDecl", "protos"),
		{name: "libraryInit", after: []string{"protos"}, bare: true, code: text(func() string { return libraryInitCode(ctx) })},
		// Общий для разбора JSON/XML/YAML/Protobuf: целевые сущности
		// создаются через rech_new_<Тип> (прототип в protos), "ОшибкаРазбора"
		// выбрасывается через rech_throw.
		{name: "structParseThrow", after: []string{"protos", "exceptions"}, when: func() bool {
			return len(prog.ParseTargets) > 0 || len(prog.XMLParseTargets) > 0 || len(prog.YAMLParseTargets) > 0 || len(prog.ProtobufParseTargets) > 0
		}, code: text(structParseThrowHelperCode)},
		{name: "requireState", when: func() bool { return ctx.usesStateFlags }, code: text(requireStateHelperCode)},
		{name: "revokeStates", when: func() bool { return ctx.usesStateFlags }, code: text(revokeStatesHelperCode)},
		{name: "panicRuntime", after: []string{"panicProtos"}, bare: true, code: text(panicRuntimeCode)},
		targetsSection(ctx, prog, "jsonParse", prog.ParseTargets, jsonRuntimeCode, "protos", "structParseThrow"),
		{name: "xmlSb", when: func() bool { return len(prog.XMLParseTargets) > 0 || len(prog.XMLSerializeTargets) > 0 }, code: lit(xmlSbCode)},
		targetsSection(ctx, prog, "xmlParse", prog.XMLParseTargets, xmlRuntimeCode, "protos", "structParseThrow", "xmlSb"),
		targetsSection(ctx, prog, "yamlParse", prog.YAMLParseTargets, yamlRuntimeCode, "protos", "structParseThrow"),
		targetsSection(ctx, prog, "protobufParse", prog.ProtobufParseTargets, protobufParseRuntimeCode, "protos", "structParseThrow"),
		// "запросить(...) как Список<Тип>": rech_new_<Тип> и Список<Тип>;
		// prog.UsesReflection на этом пути всегда true (registerDBTypesOnCall).
		targetsSection(ctx, prog, "dbRows", prog.DBRowTargets, dbRowsRuntimeCode, "protos", "genericsAfterEntities", "db"),
		// Сериализация не создаёт сущностей и не может провалиться.
		targetsSection(ctx, prog, "jsonSerialize", prog.SerializeTargets, jsonSerializeRuntimeCode, "typedefs"),
		targetsSection(ctx, prog, "xmlSerialize", prog.XMLSerializeTargets, xmlSerializeRuntimeCode, "typedefs", "xmlSb"),
		targetsSection(ctx, prog, "yamlSerialize", prog.YAMLSerializeTargets, yamlSerializeRuntimeCode, "typedefs"),
		targetsSection(ctx, prog, "protobufSerialize", prog.ProtobufSerializeTargets, protobufSerializeRuntimeCode, "typedefs"),
		// Геттеры/сеттеры/инвокеры полей и методов зовут уже объявленные
		// функции. Прототипы box-хелперов "?Тип" - до дескрипторов (их
		// method-таблицы зовут хелперы), тела - после (тело для "?Задача"
		// ссылается на дескриптор "Задача"). См. package doc reflect.go.
		// Без целей рефлексии ("(Значение) ?Целое") - только хелперы
		// "?примитив".
		{name: "reflect", after: []string{"protos", "nullables", "nullablesAfterTypedefs"}, bare: true, when: func() bool { return prog.UsesReflection || len(prog.ReflectTargets) > 0 }, code: func() (string, error) {
			if len(prog.ReflectTargets) == 0 {
				return nullableReflectBoxHelperProtos(prog, true) + nullableReflectBoxHelpers(ctx, prog, true), nil
			}
			protos := nullableReflectBoxHelperProtos(prog, false)
			reflectCode, described, err := reflectRuntimeCode(ctx, prog.ReflectTargets, prog.Generics, prog.InterfaceImplementors)
			ctx.reflectDescribed = described
			if err != nil {
				return "", err
			}
			return protos + reflectCode + nullableReflectBoxHelpers(ctx, prog, false), nil
		}},
		{name: "anyValue", after: []string{"reflect"}, bare: true, when: func() bool { return prog.UsesReflection }, code: text(func() string { return anyValueHelpers(ctx, prog) })},
		// Ветка на каждый тип содержимого - после дескрипторов рефлексии.
		{name: "jsonAny", after: []string{"reflect", "jsonSerialize"}, bare: true, when: func() bool { return ctx.usesJSONAny }, code: text(func() string { return jsonAnyDispatchCode(ctx, prog) })},
		// rech_launch_... зовёт rech_pool_submit, точка входа потока -
		// rech_active_tasks_dec.
		{name: "threadPool", when: func() bool { return ctx.usesThreads }, code: text(func() string {
			return concurrency.ThreadPoolCode(prog.PoolShrinkEnabled, prog.PoolIdleTimeoutMs)
		})},
		{name: "activeTasks", when: func() bool { return ctx.usesThreads || ctx.usesActiveTaskWait }, code: lit(concurrency.ActiveTasksCode)},
		// Обёртки "запустить"/"дождаться", "&имя" и тела лямбд заполняются
		// при генерации тел функций, но стоят в файле раньше них.
		builderSection("tasks", &ctx.taskCode, "threadPool", "activeTasks", "protos", "exceptions"),
		builderSection("callables", &ctx.callableCode, "protos"),
		// Тело конструктора может ссылаться на дескриптор рефлексии
		// (&rech_type_meta_X), объявленный в reflect.
		builderSection("ctors", &p.ctors, "protos", "reflect"),
		{name: "body", after: []string{"protos", "vtables", "ctors", "tasks", "callables"}, bare: true, code: text(p.body.String)},
		{name: "serviceMain", after: []string{"body"}, when: func() bool { return ctx.service }, code: lit(process.ServiceMainCode)},
	}
}
