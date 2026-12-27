// GenerateFromIR - единственный C backend Rech, транслирует
// internal/ir.Program (уже полностью проверенный internal/semantic) в
// исходник на C. Вызывается напрямую из internal/compiler.
//
// Использует общую для пакета инфраструктуру, не зависящую от IR как
// такового (mangleName/mangleVar/mangleType/mangleField/mangleMethod,
// valueType, printCall, escapeCString, formatFloatLiteral, indent,
// builtinCallCode, generic-коллекции - см. соседние файлы пакета).
package cbackend

import (
	"fmt"
	"strings"

	"github.com/IlyaFeoktistov/Rech/internal/backend/cbackend/runtime/collections"
	"github.com/IlyaFeoktistov/Rech/internal/backend/cbackend/runtime/http2"
	"github.com/IlyaFeoktistov/Rech/internal/backend/cbackend/runtime/interfacestub"
	"github.com/IlyaFeoktistov/Rech/internal/backend/cbackend/runtime/syncprim"
	"github.com/IlyaFeoktistov/Rech/internal/ir"
	"github.com/IlyaFeoktistov/Rech/internal/rtmsg"
	"github.com/IlyaFeoktistov/Rech/internal/semantic"
)

// byteListType - см. internal/semantic/bytesio.go, тот же принцип
// дублирования имени константой в обоих пакетах (не импорта internal/
// semantic отсюда), что и у image.EntityName (runtime/image) -
// runtime/bytesio получает мангленное имя параметром (см. её package doc),
// а не читает эту константу сама, поэтому дублирования между ней и этим
// файлом нет - только между этим файлом и internal/semantic.
const byteListType = "Список<Байт>"

// irGenCtx - состояние генерации из IR: флаги использованных
// runtime-хелперов (как ctx.usesConcat/usesStrCmp),
// сущности программы по имени (нужно NewExpr - её Args позиционны, без
// имён полей, см. package doc ir.NewExpr - имена нужны только здесь, для
// designated initializer в C) и имя сущности-владельца метода, который
// сейчас генерируется ("" - вне метода, thisEntity делает ThisExpr
// типизируемым без внешнего контекста, как ctx.thisEntity в AST-пути).
// Символьной таблицы переменных здесь, в отличие от AST-пути, нет вообще -
// IR-узлы (Identifier.Type, BinaryExpr.Type) уже несут тип, разрешённый
// internal/semantic, генератору достаточно его прочитать, а не искать по
// имени - в этом и смысл (тип решается один раз, не в каждом
// backend'е заново).
type irGenCtx struct {
	// release - релизная сборка (ir.Program.Release): без стека вызовов
	// (releaseTraceHelper) и без #line.
	release bool
	// srcFile - исходник Rech генерируемой функции/метода/конструктора
	// (абсолютный путь) для #line, "" - вне тела (line_directives.go).
	srcFile    string
	usesConcat bool
	// builtinFlags - единая таблица диспетчеризации builtinCallCode
	// (usesPanic из неё же покрывает "утверждать"/деление на ноль -
	// generic-коллекции учтены отдельно через usesGenerics/prog.Generics в
	// GenerateFromIR, не через этот флаг).
	builtinFlags
	// intDivMod/uintDivMod - какая именно комбинация (ширина × "/" или "%")
	// целочисленного деления реально понадобилась программе (см.
	// generateIRArithmetic) - по одному биту на комбинацию, не общий флаг на
	// всё семейство: rech_int_divN/rech_int_modN - НАСТОЯЩИЙ C-тип своей
	// ширины (int8_t/int16_t/int32_t/long long), не общий "widen до 64 бит и
	// усечь обратно" - неиспользуемая static-функция другой ширины/операции
	// была бы предупреждением (потенциально ошибкой при -Werror) у
	// настоящего cc, значит эмитировать нужно ТОЧНО использованные
	// комбинации. intDivMod - для Целое/Целое8/16/32/64 (Целое и Целое64
	// делят один и тот же 64-битный хелпер, div64/mod64 - оба на "long long",
	// это один и тот же C-тип по значению); uintDivMod - для Натуральное/
	// Натуральное8/16/32/64 (Натуральное и Натуральное64 аналогично делят
	// uint64-хелпер).
	intDivMod  intDivModUsage
	uintDivMod intDivModUsage
	// usesShow - нужны ли функции показа (rech_show_...) - генерируются
	// только если "показать" реально встретилось в программе.
	usesShow bool
	// structEqEntities - какие именно "структуры" программы нуждаются в
	// rech_struct_eq_... (struct_eq.go - "==" для
	// структур) - В ОТЛИЧИЕ от usesShow/showFuncs выше (генерируются для
	// ВСЕХ сущностей программы разом, раз показ умеет напечатать ЛЮБОЕ
	// поле каким-нибудь способом, generateIRShowExpr), здесь так нельзя:
	// semantic (structFieldsEquatable, internal/semantic/cast.go) проверяет
	// поля ТОЛЬКО той структуры, что реально сравнивается "==" (и,
	// рекурсивно, вложенные структуры-поля) - непроверенная сторонняя
	// структура программы (например, внутренний builtin-тип с nullable-
	// полем) не переживёт слепую попытку сравнить её поля через "==" -
	// значит генерировать можно ТОЛЬКО для того множества, что
	// registerStructEqEntity реально собрал (struct_eq.go), не для всех
	// prog.Entities. nil - "==" структуры ни разу не встретился.
	structEqEntities map[string]bool
	// usesDictString - хотя бы один "Словарь<Строка, ...>" использован в
	// программе - хеш/сравнение ключа-строки (dictCollectionCCode)
	// используют strcmp, значит нужен "#include <string.h>" - отдельный от
	// usesGenerics флаг (не каждый generic-тип - строковый Словарь), тем же
	// принципом осторожности, что и у остальных #include-флагов: включать
	// string.h без нужды означает риск конфликта с "внешняя функция",
	// объявляющей настоящие strlen/strcmp/... с несовпадающими типами.
	usesDictString bool
	// usesCast - нужны ли рантайм-хелперы явных кастов (castHelpers) - только
	// для приведений с участием "Строка" (разбор/форматирование); прямые
	// числовые приведения (Целое/Дробное/Действительное/Символ/Байт между
	// собой) - обычный C-каст, без хелперов.
	usesCast bool
	// usesDecimal - нужны функции "Десятичное" (decimalRuntime).
	usesDecimal bool
	// includesStringH/includesStdlibH/includesMathH - взведены (один раз,
	// после генерации ВСЕХ тел функций/методов - см. generateSource) в
	// точности когда сама программа реально включит "#include <string.h>"/
	// "<stdlib.h>"/"<math.h>" по СОБСТВЕННЫМ причинам (usesMemcpy/usesCast/
	// usesMath/... - см. их же сборку ниже).
	includesStringH bool
	// usesText - хоть одна точка входа внешних байт в Строку (файлы,
	// сокеты, процессы, БД, FFI, строка_из_байт, декодеры) - эмитит
	// strutil.TextCode.
	usesText        bool
	includesStdlibH bool
	includesMathH   bool
	// usesGC - нужен ли Boehm GC (#include <gc.h>, GC_INIT(), см.
	// generateIREntityCtor) - только если в программе есть хотя бы одна
	// ссылочная сущность ("сущность"/"класс", не "структура"). internal/
	// toolchain.CC решает, добавлять ли "-lgc" при линковке, по тому же
	// признаку (наличию "#include <gc.h>" в сгенерированном файле), не по
	// отдельному флагу - libgc не входит в стандартный C-тулчейн ни на
	// одной платформе (в отличие от -lm), линковать её для программы без
	// единой сущности означало бы новое обязательное требование к
	// окружению сборки без всякой на то нужды.
	usesGC bool
	// libMode - генерация для разделяемой библиотеки (GenerateLibFromIR),
	// не для обычной программы - см. package doc generateSource. Включает
	// атрибут видимости у C-функций, соответствующих экспортированным
	// Rech-функциям (exportAttr).
	libMode bool
	// service - "сборка.тип: служба" (ir.Program.Service): тело "главная"
	// - process.ServiceBodyName, main() - process.ServiceMainCode.
	service bool
	// mainArgsType - тип параметра "главная(имя: Список<Строка>)", "" - без
	// параметра: нужен ли rech_main_args (main_args.go).
	mainArgsType string
	entities     map[string]*ir.Entity
	// generics - имена generic-инстанциаций (Список<T>/Стопка<T>/
	// Очередь<T>/Словарь<К, В>) из prog.Generics - entityIsRef обращается
	// сюда для ЛЮБОГО имени, не найденного в entities (значит это либо
	// generic-инстанциация, либо опечатка/баг компилятора выше по
	// конвейеру, которая уже должна была быть отловлена семантикой) - см.
	// package doc entityIsRef.
	generics map[string]bool
	// nullableInner - каноническое имя "?Тип" (ir.Type.Entity) -> его
	// внутренний Тип, из prog.Nullables - нужен там, где по значению уже
	// известного KindNullable ir.Type требуется добраться до внутреннего
	// типа без повторного разбора строки (см. generateIRShowExpr).
	nullableInner map[string]ir.Type
	// exportedFuncNames/exportedEntityNames - имена функций/сущностей,
	// помеченных "экспортировать" (prog.Functions[i].Exported/
	// prog.Entities[i].Exported) - funcCName/entityCName (mangle.go)
	// сверяются с ними, чтобы дать C-символу настоящее (не транслитерированное)
	// имя именно у публичного ABI разделяемой библиотеки, оставив внутренние
	// (неэкспортированные) объявления как есть, за mangleName/mangleType.
	exportedFuncNames   map[string]bool
	exportedEntityNames map[string]bool
	// exportedMethods - сущность -> имя метода -> помечен "экспортировать"
	// (prog.Entities[i].Methods[j].Exported) - methodCName (mangle.go)
	// сверяется с ним тем же принципом, что exportedFuncNames/
	// exportedEntityNames выше, но отдельным полем (метод не однозначно
	// определён одним только именем без сущности-владельца).
	exportedMethods map[string]map[string]bool
	// exportedCtors - сущность -> конструктор помечен "экспортировать"
	// (prog.Entities[i].Ctor.Exported) - ctorCName (mangle.go) сверяется с
	// ним тем же принципом, что exportedMethods выше.
	exportedCtors map[string]bool
	// pointerInner - каноническое имя "Указатель<T>" (ir.Type.Entity) -> T,
	// из prog.Pointers - тот же принцип, что и nullableInner выше, нужен
	// valueType.cType, чтобы построить C-тип "T *" по одному только имени.
	pointerInner map[string]ir.Type
	// arrays - каноническое имя "T[N]" -> инстанциация (prog.Arrays);
	// arraysEmitted - чей typedef уже записан (array.go).
	arrays        map[string]ir.ArrayInstantiation
	arraysEmitted map[string]bool
	// usesArrayIndex - есть "массив[i]" (rech_arr_idx, array.go).
	usesArrayIndex bool
	// zeroFuncs - функции нулевых значений со строками внутри
	// (zeroValueCode, array.go), zeroFuncsEmitted - уже записанные.
	zeroFuncs        strings.Builder
	zeroFuncsEmitted map[string]bool
	// externCNames - Rech-facing имя (Alias) внешней функции -> настоящий
	// C-символ (CName), из prog.ExternFuncs: CallExpr.Callee несёт Alias,
	// вызывается по CName, не по mangleName(Alias) (тот не имеет отношения
	// к настоящему символу).
	externCNames map[string]string
	// externHeaders - prog.ExternHeaders ("сборка.заголовки" файла проекта,
	// internal/project.File.Заголовки) - nil, если проект их не объявил.
	// Непусто - каждый эмитится "#include <...>" (generateSource); прототипы
	// "внешняя функция" с ним не конфликтуют (свои C-имена, extern_symbols.go).
	externHeaders []string
	thisEntity    string

	// interfaces - интерфейсы программы по имени (см.
	// internal/backend/cbackend/vtable.go).
	interfaces map[string]*ir.Interface
	// interfaceImplementors - см. package doc ir.Program.InterfaceImplementors -
	// нужен reflectCheckedUnboxExprCode для "значение как ИмяИнтерфейса"
	// (число реализующих сущностей - в rech_unbox_check_iface(...) на месте
	// вызова, сам массив - interfaceImplementorsArrayName).
	interfaceImplementors map[string][]string
	// entityInterfaces - см. package doc ir.Program.EntityInterfaces - нужен
	// reflectGen.ensure/typeDescriptorCode для дескриптора сущности (поле
	// "interfaces"/"число_интерфейсов"/"получить_интерфейс"/"реализует_ли").
	entityInterfaces map[string][]string
	// dispatchSlots/dispatchParticipants/usesVtable - см. package doc
	// vtable.go, computeDispatch.
	dispatchSlots        map[string]int
	dispatchParticipants map[string]bool
	usesVtable           bool

	// excTypeIDs/excIsaTable - см. internal/backend/cbackend/exceptions.go,
	// buildIsaTable. usesExceptions - "выбросить"/"попытаться"/"относится
	// к" (с реальной проверкой типа - см. needsDispatch в generateIRIsExpr)
	// реально встретились в программе (в отличие от usesVtable, участие в
	// наследовании/интерфейсах само по себе не требует рантайма исключений) -
	// гейтит #include <setjmp.h> и весь блок рантайм-хелперов разом
	// (jmp_buf-кадры и rech_isa - один блок, не два отдельных гейта: "только
	// относится к, без единого попытаться" всё равно тянет за собой
	// неиспользуемые jmp_buf-хелперы - принято ради простоты одного гейта).
	// tryCounter - счётчик для уникальных имён C-переменных вложенных
	// "попытаться" (см. generateIRTryStmt).
	excTypeIDs   map[string]int
	excTypeNames []string
	// prog - программа целиком (display - имена из исходника).
	prog           *ir.Program
	excIsaTable    [][]bool
	usesExceptions bool
	tryCounter     int

	// irFuncs - функции программы по имени (нужно generateIRLaunchExpr,
	// чтобы найти параметры/тип результата обёрнутой функции - см.
	// internal/backend/cbackend/concurrency.go, ensureTaskWrapper).
	irFuncs map[string]*ir.Function
	// taskCode - обёртки задач (concurrency.go): структура задачи и
	// rech_await_... - один раз на сигнатуру (taskSigsEmitted), запуск на
	// потоке ОС (threadLaunchEmitted) и на корутине (coroLaunchEmitted) -
	// отдельно, по первой встрече каждого вида; taskSyncEmitted - общая для
	// всех сигнатур синхронизация потока. Заполняется по ходу генерации
	// тела, вставляется в файл в нужном месте в конце. usesThreads -
	// гейтит #include <pthread.h>/поточные заголовки Windows и пул
	// воркеров; usesCoroutines (ИЛИ usesSockets - сетевые builtin'ы
	// опираются на планировщик) - рантайм корутин (runtime/concurrency/
	// coroutine.go) целиком.
	taskCode            strings.Builder
	taskSigsEmitted     map[string]bool
	threadLaunchEmitted map[string]bool
	coroLaunchEmitted   map[string]bool
	taskSyncEmitted     bool
	usesThreads         bool
	usesCoroutines      bool

	// usesMutex - хотя бы одна "Блокировка" реально встретилась в
	// программе (см. internal/backend/cbackend/mutex.go) - гейтит
	// дополнительно (наравне с usesThreads) #include <pthread.h> на POSIX и
	// сам блок mutexRuntimeCode.
	usesMutex bool

	// usesSemaphore - хотя бы один "Семафор" реально встретился в
	// программе (см. internal/backend/cbackend/semaphore.go) - тот же
	// принцип, что usesMutex выше, отдельный флаг (программа с ОДНОЙ
	// "Блокировкой" не должна тянуть за собой semaphoreRuntimeCode и
	// наоборот).
	usesSemaphore bool

	// usesDBTransaction - хотя бы один "Транзакция" реально встретился в
	// программе (см. internal/backend/cbackend/dbtx.go) - "начать_транзакцию"
	// уже подразумевает prog.UsesDB (dbFuncNames, internal/semantic/db.go),
	// но dbtx.go эмитируется отдельно, только когда реально нужен - программа
	// с обычной "БД" без единой транзакции не должна тянуть за собой этот
	// рантайм.
	usesDBTransaction bool

	// usesStateFlags - хотя бы одна сущность программы объявляет
	// "состояние:" (ir.Entity.HasStateFlags - уже включает потомков без
	// собственного "состояние:", см. package doc) - гейтит "#include
	// <stddef.h>" (offsetof) и rech_require_state (internal/backend/
	// cbackend/typestate.go). Вычисляется сразу из prog.Entities
	// (generateSource), а не по факту встреченного StateCheckExpr во время
	// генерации тела - структурное поле "state_flags" в C-структуре нужно
	// уже ради самого BecomeStmt (пишет в него), даже если в итоге ни один
	// вызов не потребовал рантайм-проверки.
	usesStateFlags bool

	// usesStaticInit - хотя бы одно статическое поле сущности/структуры
	// программы объявлено со значением по умолчанию ("=") - гейтит вызов
	// rech_init_statics() из main() (см. internal/backend/cbackend/
	// statics.go, staticFieldsInitCode).
	usesStaticInit bool
	// usesGlobalInit - в программе есть переменные уровня модуля - гейтит
	// вызов rech_init_globals() из main() (globals.go).
	usesGlobalInit bool

	// usesAnyText/usesAnyEq - "${з}"/"вывести з" и "==" у "Значение"
	// (any_value.go).
	usesAnyText bool
	usesAnyEq   bool
	// usesAnyShow - "показать" у "Значение" (rech_any_show, any_value.go);
	// reflectDescribed - сущности/коллекции, получившие дескриптор
	// (reflectRuntimeCode) - только их rech_any_show узнаёт по v.type.
	usesAnyShow bool
	// usesJSONAny - "сериализовать JSON" с Значение внутри
	// (rech_json_serialize_any, jsonAnyDispatchCode).
	usesJSONAny      bool
	reflectDescribed map[string]bool

	// funcRefTrampolines/lambdaFuncsEmitted/callableCode - см.
	// internal/backend/cbackend/callable.go (ensureFuncRefTrampoline/
	// ensureLambdaFunc) - тот же принцип "накопить один раз, вставить в
	// файл в конце", что и taskCode выше.
	funcRefTrampolines map[string]bool
	lambdaFuncsEmitted map[string]bool
	callableCode       strings.Builder

	// callableSigs - каноническое имя сигнатуры "Вызываемый" (ir.Type.Entity)
	// -> её разобранные Params/Result, из prog.Callables - тот же принцип,
	// что и nullableInner/pointerInner выше, нужен ffi_callback.go
	// (ensureCallbackTrampoline), чтобы построить голую C-сигнатуру
	// колбэка по одному только имени типа аргумента/поля.
	// callbackTrampolinesEmitted - дедупликация (одна сигнатура - один
	// глобальный слот + один trampoline на всю программу), тот же принцип,
	// что funcRefTrampolines/lambdaFuncsEmitted выше.
	callableSigs               map[string]ir.CallableSig
	callbackTrampolinesEmitted map[string]bool
	// rawThunksEmitted/rawThunksOptEmitted/toCallbackEmitted/
	// toCallbackOptEmitted - дедупликация FFI-преобразований "указатель на
	// функцию <-> Вызываемый" (ffi_callback.go), по сигнатуре.
	rawThunksEmitted     map[string]bool
	rawThunksOptEmitted  map[string]bool
	toCallbackEmitted    map[string]bool
	toCallbackOptEmitted map[string]bool
	// usesMemcpy - лямбда с хотя бы одним захватом реально встретилась в
	// программе (окружение замыкания строится через memcpy, см.
	// generateIRLambdaExpr) - гейтит "#include <string.h>", как и
	// usesConcat/usesCast и т. п.
	usesMemcpy bool

	// capturedRedirect - активно только во время генерации ТЕЛА лямбды
	// (ensureLambdaFunc) с хотя бы одним захватом: имя захваченной
	// переменной -> C-выражение, читающее/пишущее её через окружение
	// (rech_captured->...), а не через обычную локальную C-переменную (см.
	// varRef) - без этого запись внутри тела лямбды мутировала бы только
	// временную копию, живущую до конца вызова, а не общее для ВСЕХ
	// вызовов ОДНОГО И ТОГО ЖЕ значения лямбды хранилище (счётчик,
	// накапливающий между вызовами - типичный сценарий замыкания).
	// Сохраняется/восстанавливается вокруг вложенной лямбды (лямбда внутри
	// лямбды может сама что-то захватывать транзитивно из внешней -
	// её собственный capturedRedirect не должен добавляться к уже
	// активному, а полностью его временно заменять на время своего тела).
	capturedRedirect map[string]string

	// cleanupStack - действия, которые обязан выполнить "вернуть" ПЕРЕД
	// настоящим C `return`, если он встретился лексически внутри
	// охватывающего "попытаться" (внутри его Body/CatchBody - см.
	// exceptions.go, generateIRReturnStmt/emitCleanupUnwind) - каждый узел
	// "попытаться" добавляет сюда одно действие (восстановление
	// rech_catch_top до значения ДО себя, плюс запуск "окончательно", если
	// оно есть у узла) на время генерации своего Body/CatchBody и снимает
	// его после (append/срез, обычный стек). При возврате действия
	// прогоняются в ОБРАТНОМ порядке (LIFO - самый внутренний "попытаться"
	// первым), потому что raw C `return`, в отличие от "выбросить"/паники
	// (setjmp/longjmp, восстанавливается самим рантаймом), никак не
	// взаимодействует с rech_catch_top сам по себе. Сохраняется/
	// восстанавливается вокруг тела лямбды тем же принципом, что и
	// capturedRedirect выше - "вернуть" внутри лямбды принадлежит ЕЁ
	// собственной C-функции, не может видеть кадры внешнего попытаться.
	cleanupStack []cleanupAction

	// chainTmpCounter/chainTmpPreamble/curIndent - материализация получателя
	// вызова метода/присваивания полю, когда получатель ("структура",
	// значение) - не адресуемое выражение (результат вызова, а не
	// переменная/поле/"этот") - см. materializeIfNeeded. curIndent - отступ
	// ТЕКУЩЕЙ инструкции (обновляется в generateIRStmt перед разбором её
	// тела) - туда же, тем же отступом, попадает и объявление временной
	// переменной. chainTmpPreamble копится, пока разбирается ОДНА
	// инструкция (сколько угодно уровней цепочки внутри одного выражения -
	// каждый добавляет свою строку) - generateIRStmt сбрасывает и сбрасывает
	// в sb перед собственной строкой инструкции, см. package doc там же.
	chainTmpCounter  int
	chainTmpPreamble []string
	curIndent        string

	// loopStack - один кадр на каждый ОХВАТЫВАЮЩИЙ в точке генерации цикл
	// (WhileStmt/ForStmt/ForEachStmt/CStyleForStmt), от САМОГО ВНЕШНЕГО
	// (индекс 0) до самого внутреннего (последний) - читается только
	// ir.BreakStmt/ir.ContinueStmt (emitLoopJump, break_continue.go).
	// "прервать N"/"продолжить N" индексирует его с конца:
	// loopStack[len(loopStack)-N] - N-й по счёту цикл, считая текущий (N=1 -
	// ближайший). cleanupBase - len(cleanupStack) В МОМЕНТ входа
	// в тело ЭТОГО цикла: "прервать"/"продолжить" обязаны прогнать
	// (restoreCatchTop/"окончательно") только действия, добавленные ВНУТРИ
	// цикла (вложенным "попытаться" МЕЖДУ началом цикла и самой инструкцией,
	// в т. ч. и вложенными циклами МЕЖДУ целевым циклом и инструкцией при
	// N>1) - НЕ действия внешних "попытаться", охватывающих цикл СНАРУЖИ
	// (тот кадр перехвата остаётся активным - цикл прерывается,
	// "попытаться" вокруг него ещё не закончилось). continueTarget/
	// breakTarget - всегда непустые уникальные метки (loopLabelCounter) -
	// раньше (до "прервать N") While/For/ForEach обходились голым C
	// `break`/`continue` (корректны сами по себе для БЛИЖАЙШЕГО цикла) и
	// только CStyleForStmt заводил метку continueTarget (Post -
	// произвольная Rech-инструкция, НЕ помещается в заголовок C `for` как
	// выражение - "продолжить" обязан сначала исполнить её, что raw C
	// `continue` там сделать не может, см. package doc generateIRCStyleFor
	// в break_continue.go) - с "прервать N"/"продолжить N" цель может быть
	// ЛЮБЫМ охватывающим циклом, не только ближайшим, а raw `break`/
	// `continue` способны адресовать только ближайший - единый label-based
	// `goto` для ВСЕХ четырёх видов цикла проще и надёжнее, чем два разных
	// кодовых пути в зависимости от N. continueTarget - метка сразу ПЕРЕД
	// закрывающей "}" тела цикла (у CStyleForStmt - перед Post, как и
	// раньше); breakTarget - метка СРАЗУ ПОСЛЕ всего цикла целиком (после
	// Post у CStyleForStmt - "прервать" не должен его исполнять). Кадр
	// сохраняется/восстанавливается вокруг тела лямбды тем же принципом,
	// что и cleanupStack/capturedRedirect выше - "прервать"/"продолжить"
	// внутри лямбды не могут видеть цикл, в котором эта лямбда лексически
	// объявлена (её тело - СОБСТВЕННАЯ C-функция).
	loopStack []loopFrame
	// loopLabelCounter - счётчик уникальных меток break/continue у ЛЮБОГО
	// вида цикла (rech_loop_break_N/rech_loop_continue_N) - как tryCounter у
	// попытаться, растёт на каждый узел, никогда не переиспользуется в
	// пределах одной программы.
	loopLabelCounter int

	// body - соглашение C-функции, тело которой сейчас генерируется (см.
	// bodyKind) - читается ir.ReturnStmt.
	body bodyKind
}

// loopFrame - см. package doc irGenCtx.loopStack.
type loopFrame struct {
	cleanupBase    int
	continueTarget string
	breakTarget    string
}

// materializeIfNeeded - получатель вызова метода/присваивания полю не
// адресуем НАПРЯМУЮ (не переменная/поле/"этот", результат вызова
// функции/метода/конструктора) - у "структура" (значение) в C нет
// постоянного адреса, "&(code)"/"(code).поле = ..." невалидны для rvalue.
// Заводит временную C-переменную (объявление копится в
// ctx.chainTmpPreamble, generateIRStmt вставляет её ПЕРЕД строкой текущей
// инструкции) и возвращает её имя вместо code - у переменной уже есть
// адрес, дальше generateIRAddressableExpr/FieldAssign работают с ней как с
// любым обычным адресуемым получателем. Для получателя-ссылки
// (сущность/интерфейс) вызывать не нужно - у неё "&"/материализация не
// нужны вообще (см. receiverIsPointer), поэтому здесь их не различает -
// вызывается только из веток, уже отфильтровавших "не указатель".
func (ctx *irGenCtx) materializeIfNeeded(receiver ir.Expr, code string) string {
	if isAddressableIR(ctx, receiver) {
		return code
	}
	ctx.chainTmpCounter++
	name := fmt.Sprintf("rech_chain_tmp%d", ctx.chainTmpCounter)
	cType := fromIRType(ir.TypeOf(receiver)).cType(ctx)
	ctx.chainTmpPreamble = append(ctx.chainTmpPreamble, fmt.Sprintf("%s%s %s = %s;\n", ctx.curIndent, cType, name, code))
	return name
}

// isAddressableIR - IR-эквивалент internal/semantic.receiverAddressable
// (переменная/"этот"/доступ к полю), но для доступа к полю - рекурсивно:
// `x.a.b` адресуем, только если адресуем сам `x` (пока цепочка не упрётся
// в получатель-указатель, для которого "->" валиден на ЛЮБОМ rvalue-коде
// слева, см. receiverIsPointer) - `создать().a.b` НЕ адресуем целиком, хотя
// сам узел верхнего уровня - FieldAccess, как и в адресуемом случае.
func isAddressableIR(ctx *irGenCtx, e ir.Expr) bool {
	switch v := e.(type) {
	case *ir.Identifier, *ir.ThisExpr:
		return true
	case *ir.DerefExpr:
		// "*п", "п[i]" - в C lvalue: запись "(*п).поле = x" идёт по адресу.
		return true
	case *ir.ArrayIndexExpr:
		return isAddressableIR(ctx, v.Array)
	case *ir.FieldAccess:
		if ctx.receiverIsPointer(v.Receiver) {
			return true
		}
		return isAddressableIR(ctx, v.Receiver)
	default:
		return false
	}
}

// varRef - C-выражение, читающее/пишущее переменную name в текущей точке
// кодогенерации - обычная локальная C-переменная (mangleVar), кроме случая
// "name - переменная, захваченная лямбдой, тело которой сейчас генерируется"
// (см. ctx.capturedRedirect) - единственная точка, которую генерация
// Identifier/Assign/IncDecExpr спрашивает про имя переменной, чтобы не
// дублировать эту проверку в каждом из них по отдельности.
func varRef(ctx *irGenCtx, name string) string {
	if expr, ok := ctx.capturedRedirect[name]; ok {
		return expr
	}
	return mangleVar(name)
}

// receiverIsPointer - true, если C-выражение, которое сгенерирует
// generateIRExpr(ctx, receiver), уже само по себе указатель ("Тип *"), а не
// значение ("Тип"). Три места используют один и тот же ответ на один и тот
// же вопрос: FieldAccess/FieldAssign (выбор "." против "->") и передача
// получателя в вызов метода (нужен ли "&", чтобы получить указатель для
// скрытого "Тип *this_"). ThisExpr не требует особого случая здесь - её
// собственная кодогенерация (case *ir.ThisExpr) уже возвращает строку в
// ТОЙ ЖЕ форме, что и любое другое выражение того же статического типа
// (указатель "this_" для ссылочной сущности, разыменованное "(*this_)" для
// структуры) - единообразие с TypeOf(receiver) держится сразу на обеих
// сторонах.
//
// KindInterface - всегда указатель (представлен как "void *", как и общий
// vtable-заголовок - см. package doc vtable.go), безусловно, без отдельного
// случая "интерфейс по значению": в языке такого нет вовсе, у интерфейса
// нет полей, значит нет и compound-literal представления. FieldAccess/
// FieldAssign сюда с интерфейсным получателем никогда не попадают
// (семантический анализ отклоняет доступ к полю через интерфейсное
// значение раньше) - это ветвление имеет значение только для получателя
// вызова метода.
func (ctx *irGenCtx) receiverIsPointer(receiver ir.Expr) bool {
	t := ir.TypeOf(receiver)
	if t.Kind == ir.KindInterface {
		return true
	}
	return t.Kind == ir.KindEntity && ctx.entityIsRef(t.Entity)
}

// entityIsRef - true, если name - объявленная "сущность"/"класс" (ссылочная
// семантика по умолчанию - сущность как указатель, GC_MALLOC), а не
// "структура" (по значению), ИЛИ generic-инстанциация (Список<T>/
// Стопка<T>/Очередь<T>/Словарь<К, В>, ctx.generics - они регистрируются
// отдельно, в prog.Generics, не в prog.Entities). Generic-коллекции -
// ссылочные, как в interp: копия обёртки по значению делила бы буфер, но
// resize в одной копии не был бы виден в другой - мутации терялись бы.
func (ctx *irGenCtx) entityIsRef(name string) bool {
	if ent, ok := ctx.entities[name]; ok {
		return !ent.IsStruct
	}
	return ctx.generics[name]
}

// GenerateFromIR возвращает исходник на C, соответствующий программе prog -
// обычная программа, требует функцию "главная" (см. generateSource).
func GenerateFromIR(prog *ir.Program) (string, error) {
	return generateSource(prog, false)
}

// GenerateLibFromIR - как GenerateFromIR, но для разделяемой библиотеки
// (`rech build --lib`): "главная" не обязательна (библиотека не
// исполняется как программа), а вторым результатом возвращается текст
// C-заголовка (.h) с прототипами объявлений, помеченных "экспортировать" -
// см. header.go. Третий результат - публичный интерфейс в синтаксисе Rech
// (.rechi), РАЗБИТЫЙ по исходным файлам библиотеки (см. package doc
// interfacestub.GenerateByFile) - ключ карты - путь файла-источника
// относительно libRoot без расширения, "" у libRoot == "" (без файла
// проекта - один плоский результат).
func GenerateLibFromIR(prog *ir.Program, libRoot string) (cSource, header string, interfaceStubs map[string]string, err error) {
	cSource, err = generateSource(prog, true)
	if err != nil {
		return "", "", nil, err
	}
	header, err = generateHeader(prog)
	if err != nil {
		return "", "", nil, err
	}
	interfaceStubs, err = interfacestub.GenerateByFile(prog, libRoot)
	if err != nil {
		return "", "", nil, err
	}
	return cSource, header, interfaceStubs, nil
}

// cParts - куски C-файла, построенные generateSource до сборки: типы,
// коллекции, обёртки "?Тип", прототипы и тела функций. Порядок их вывода -
// таблица fileSections (assemble.go).
type cParts struct {
	typedefs, typedefsAfterCallables, earlyArrays, vtables, ctors       strings.Builder
	genericsCode, genericsCodeAfterCallables, genericsCodeAfterEntities strings.Builder
	indexSafeGetCode, toListCode                                        strings.Builder
	nullablesCode, nullablesAfterTypedefs, nullablesAfterCallables      strings.Builder
	nullablesAfterLateCallables                                         strings.Builder
	callableTypedefs, callableTypedefsAfterEntities                     strings.Builder
	showFuncs, showProtos, structEqFuncs, structEqProtos, protos, body  strings.Builder
	staticDecl, staticInit, globalDecl, globalInit                      string
	generics                                                            map[string]bool
	usesStateFlags                                                      bool
}

// generateSource - общее тело GenerateFromIR/GenerateLibFromIR. libMode
// снимает требование функции "главная" (см. hasEntryPoint ниже) и включает
// атрибут видимости у экспортированных функций (exportAttr) - линковка в
// разделяемую библиотеку без этого сделала бы видимым снаружи КАЖДЫЙ символ
// программы, не только помеченные "экспортировать" (internal/toolchain.CC
// добавляет "-fvisibility=hidden" при сборке библиотеки на Linux/macOS
// именно ради этого атрибута - см. package doc там).
func generateSource(prog *ir.Program, libMode bool) (string, error) {
	if err := checkManglingCollisions(prog); err != nil {
		return "", err
	}
	p := &cParts{}
	var err error

	entities := map[string]*ir.Entity{}
	nullableInner := map[string]ir.Type{}
	for _, n := range prog.Nullables {
		nullableInner[n.Name] = n.Inner
	}
	pointerInner := map[string]ir.Type{}
	for _, p := range prog.Pointers {
		pointerInner[p.Name] = p.Inner
	}
	arrays := map[string]ir.ArrayInstantiation{}
	for _, a := range prog.Arrays {
		arrays[a.Name] = a
	}
	callableSigs := map[string]ir.CallableSig{}
	for _, sig := range prog.Callables {
		callableSigs[sig.Name] = sig
	}
	exportedFuncNames := map[string]bool{}
	for _, fn := range prog.Functions {
		if fn.Exported {
			exportedFuncNames[fn.Name] = true
		}
	}
	exportedEntityNames := map[string]bool{}
	for _, ent := range prog.Entities {
		if ent.Exported {
			exportedEntityNames[ent.Name] = true
		}
	}
	exportedMethods := buildExportedMethods(prog)
	exportedCtors := buildExportedCtors(prog)
	usesGC := false
	p.usesStateFlags = false
	for _, ent := range prog.Entities {
		entities[ent.Name] = ent
		if !ent.IsStruct {
			usesGC = true
		}
		if ent.HasStateFlags {
			p.usesStateFlags = true
		}
		if ent.Name == http2.StreamTypeC {
			// "HTTP2Поток" сам - структура (IsStruct, не попадает под
			// проверку выше), но её РАНТАЙМ (http2.go - сессия/поток
			// nghttp2, заголовки, растущие буферы) выделяет память через
			// GC_MALLOC независимо от того, есть ли в программе хоть одна
			// ссылочная сущность - тем же принципом, что prog.UsesDB/
			// len(prog.Generics)>0 ниже.
			usesGC = true
		}
	}
	for _, t := range prog.ReflectTargets {
		// Боксирование структуры ("(Значение) x") GC_MALLOC'ит независимую
		// копию (см. reflectBoxStructFuncName, reflect.go) - программа без
		// единой ссылочной сущности, но с рефлексией над структурой, всё
		// равно нуждается в Boehm GC.
		if ent, ok := entities[t.Entity]; ok && ent.IsStruct {
			usesGC = true
		}
	}
	if prog.UsesDB {
		// БД (internal/backend/cbackend/db.go) выделяет rech_db_t и копии
		// текстовых значений через GC_MALLOC - независимо от того, есть ли в
		// программе хоть одна ссылочная сущность.
		usesGC = true
	}
	if len(prog.Generics) > 0 {
		// Список/Стопка/Очередь/Словарь - ссылочные (см. entityIsRef),
		// конструктор ("новый Список<T>()") выделяет память через
		// GC_MALLOC (genericCtorCCode) - независимо от того, есть ли в
		// программе хоть одна пользовательская ссылочная сущность.
		usesGC = true
	}
	externCNames := map[string]string{}
	for _, ext := range prog.ExternFuncs {
		externCNames[ext.Alias] = ext.CName
	}
	interfaces := map[string]*ir.Interface{}
	for _, iface := range prog.Interfaces {
		interfaces[iface.Name] = iface
	}
	participants, slots := computeDispatch(prog)
	excTypeIDs, excTypeNames, excIsaTable := buildIsaTable(prog, participants)
	p.generics = make(map[string]bool, len(prog.Generics))
	for _, g := range prog.Generics {
		p.generics[g.Name] = true
	}
	ctx := &irGenCtx{
		prog:                  prog,
		release:               prog.Release,
		entities:              entities,
		generics:              p.generics,
		nullableInner:         nullableInner,
		pointerInner:          pointerInner,
		arrays:                arrays,
		arraysEmitted:         map[string]bool{},
		zeroFuncsEmitted:      map[string]bool{},
		callableSigs:          callableSigs,
		exportedFuncNames:     exportedFuncNames,
		exportedEntityNames:   exportedEntityNames,
		exportedMethods:       exportedMethods,
		exportedCtors:         exportedCtors,
		externCNames:          externCNames,
		externHeaders:         prog.ExternHeaders,
		usesGC:                usesGC,
		usesStateFlags:        p.usesStateFlags,
		libMode:               libMode,
		service:               prog.Service,
		interfaces:            interfaces,
		interfaceImplementors: prog.InterfaceImplementors,
		entityInterfaces:      prog.EntityInterfaces,
		dispatchParticipants:  participants,
		dispatchSlots:         slots,
		// usesVtable - хотя бы одна сущность участвует в диспетчеризации
		// (participants), не "есть хотя бы один слот" (slots) - сущность
		// без единого метода (например, системная "Исключение" и её
		// маркерные наследники без переопределений) всё равно получает
		// поле vt в своей C-структуре (см. generateIREntityStruct), значит
		// rech_vtable/rech_vtable_header обязаны быть объявлены, даже если
		// slots в итоге пуст.
		usesVtable:          len(participants) > 0,
		excTypeIDs:          excTypeIDs,
		excTypeNames:        excTypeNames,
		excIsaTable:         excIsaTable,
		taskSigsEmitted:     map[string]bool{},
		threadLaunchEmitted: map[string]bool{},
		coroLaunchEmitted:   map[string]bool{},
	}
	ctx.irFuncs = map[string]*ir.Function{}
	for _, fn := range prog.Functions {
		ctx.irFuncs[fn.Name] = fn
	}
	if ent, ok := entities[syncprim.MutexEntityName]; ok && ent.IsMutex {
		ctx.usesMutex = true
	}
	if ent, ok := entities[syncprim.SemaphoreEntityName]; ok && ent.IsSemaphore {
		ctx.usesSemaphore = true
	}
	if ent, ok := entities[transactionEntityName]; ok && ent.IsTransaction {
		ctx.usesDBTransaction = true
	}
	// Встроенные паники (rech_panic_as) бросаются тем же rech_throw, что и
	// исключения, а паника возможна в любой программе - рантайм
	// исключений нужен всегда.
	ctx.usesExceptions = true
	// Служба останавливается через тот же флаг, что и SIGINT/SIGTERM
	// (process.ServiceMainCode), даже если программа его не опрашивает.
	if ctx.service {
		ctx.usesShutdownFlag = true
	}
	if ctx.usesStateFlags {
		// rech_require_state (typestate.go) бросает через rech_throw -
		// сущность со "состояние:" почти всегда участвует и в
		// попытаться/поймать где-то рядом, но даже если нет - рантайм
		// исключений всё равно должен быть объявлен ДО первого возможного
		// вызова rech_require_state, а не обнаруживаться по факту (как
		// usesExceptions обычно обнаруживается) - решаем безусловно здесь,
		// а не пытаемся отследить каждое место, где реально понадобится
		// StateCheckExpr.
		ctx.usesExceptions = true
	}

	// callableCollections - имена generic-инстанциаций (Список<T>/Словарь<К,
	// В>), чей элемент/ключ - "Вызываемый" по значению - те же, что попадают
	// в genericsCodeAfterCallables ниже. Нужны уже здесь, чтобы решить, в
	// какую из двух групп typedefs/typedefsAfterCallables попадёт сущность,
	// несущая такую коллекцию полем по значению (см. их package doc).
	callableCollections := map[string]bool{}
	// entityCollections - имена generic-инстанциаций, чей ЭЛЕМЕНТ -
	// настоящая пользовательская сущность (тот же признак, что решает
	// genericsCodeAfterEntities ниже) - сигнатура "Вызываемый", несущая
	// такую коллекцию ПАРАМЕТРОМ/РЕЗУЛЬТАТОМ (не полем сущности - для этого
	// уже есть typedefsAfterCallables/genericsCodeAfterCallables), нуждается
	// в её typedef заранее (`fn` - указатель на функцию, принимающую
	// `rech_T_...коллекция *` - C проверяет полноту типа под указателем
	// внутри структуры-члена, forward declaration недостаточно без
	// отдельного `typedef struct ... rech_T_...;` до тела) - собрана здесь
	// же, до callableTypedefs ниже, чтобы решить, в какую из ДВУХ групп
	// (callableTypedefs/callableTypedefsAfterEntities) попадёт каждая
	// сигнатура.
	entityCollections := map[string]bool{}
	for _, g := range prog.Generics {
		if g.ElemType.Kind == ir.KindCallable || g.KeyType.Kind == ir.KindCallable {
			callableCollections[g.Name] = true
		}
		if g.ElemType.Kind == ir.KindEntity && entities[g.ElemType.Entity] != nil {
			entityCollections[g.Name] = true
		}
	}

	// typedefs/typedefsAfterCallables - C-структуры сущностей программы.
	// Разделены по тому же принципу, что и genericsCode/
	// genericsCodeAfterCallables ниже: сущность, несущая ПОЛЕМ ПО ЗНАЧЕНИЮ
	// коллекцию с "Вызываемый"-элементом (callableCollections выше) или сам
	// "Вызываемый" напрямую, нуждается в уже объявленных callableTypedefs/
	// genericsCodeAfterCallables - обычная сущность (подавляющее
	// большинство) по-прежнему объявляется РАНЬШЕ них, как и раньше.
	// entityNullablesEmitted - "?Сущность", чей typedef уже выведен перед
	// сущностью с таким полем (остальные - nullablesAfterTypedefs).
	entityNullablesEmitted := map[string]bool{}
	if ctx.usesVtable {
		p.typedefs.WriteString(vtableTypedefs(len(slots)))
	}
	// Массивы: без структур по значению внутри - раньше всех typedef'ов
	// (earlyArrays, их могут хранить коллекции); со структурой - перед
	// первой сущностью, у которой такое поле, остальные - после всех.
	for _, a := range prog.Arrays {
		if !arrayNeedsEntityTypedef(ctx, ir.Type{Kind: ir.KindArray, Entity: a.Name}) {
			ensureArrayTypedefs(ctx, &p.earlyArrays, ir.Type{Kind: ir.KindArray, Entity: a.Name})
		}
	}
	for _, ent := range prog.Entities {
		dest := &p.typedefs
		if !ent.IsExternStruct {
			// "внешняя структура" - поле "Вызываемый(...)" (если оно
			// есть) эмитится ниже голым указателем на функцию
			// (ffiParamCType), а не {fn, env}-структурой (callableTypedefs) -
			// в отличие от ОБЫЧНОЙ сущности с таким полем, не нуждается в
			// том, чтобы typedef колбэка был объявлен раньше.
			for _, f := range ent.Fields {
				if f.Type.Kind == ir.KindCallable || callableCollections[f.Type.Entity] || (f.Type.Kind == ir.KindNullable && ctx.nullableInner[f.Type.Entity].Kind == ir.KindCallable) {
					dest = &p.typedefsAfterCallables
					break
				}
			}
		}
		for _, f := range ent.Fields {
			ensureArrayTypedefs(ctx, dest, f.Type)
			// Поле "?Сущность" хранит обёртку по значению - её typedef
			// нужен до этой сущности (внутренняя уже объявлена выше).
			if f.Type.Kind == ir.KindNullable && !entityNullablesEmitted[f.Type.Entity] {
				if inner := ctx.nullableInner[f.Type.Entity]; inner.Kind == ir.KindEntity && entities[inner.Entity] != nil {
					entityNullablesEmitted[f.Type.Entity] = true
					dest.WriteString(collections.NullableCode(mangleType(f.Type.Entity), fromIRType(inner).cType(ctx), escapeCString(rtmsg.NullAccess)))
				}
			}
		}
		s, err := generateIREntityStruct(ctx, ent)
		if err != nil {
			return "", err
		}
		dest.WriteString(s)
	}
	for _, a := range prog.Arrays {
		ensureArrayTypedefs(ctx, &p.typedefsAfterCallables, ir.Type{Kind: ir.KindArray, Entity: a.Name})
	}

	// vtables - статические таблицы диспетчеризации участвующих сущностей
	// (см. vtable.go) - ссылаются на C-функции методов по адресу, поэтому
	// должны идти в файле ПОСЛЕ protos (иначе &rech_M_... указывал бы на
	// ещё не объявленную функцию - неявного объявления функций в C99 нет).
	for _, ent := range prog.Entities {
		if ctx.dispatchParticipants[ent.Name] {
			p.vtables.WriteString(generateVtableInstance(ctx, ent))
		}
	}

	// ctors - GC_MALLOC-конструкторы для ссылочных сущностей ("сущность"/
	// "класс", не "структура") - см. generateIREntityCtor. "структура"
	// продолжает конструироваться как compound literal прямо в месте
	// вызова (generateIRNewExpr), без отдельной функции.
	for _, ent := range prog.Entities {
		if ctx.entityIsRef(ent.Name) {
			code, err := generateIREntityCtor(ctx, ent)
			if err != nil {
				return "", fmt.Errorf("сущность %q: конструктор: %w", ent.Name, err)
			}
			p.ctors.WriteString(code)
		}
	}

	p.staticDecl = staticFieldsDecl(ctx, prog)
	p.staticInit, err = staticFieldsInitCode(ctx, prog)
	if err != nil {
		return "", err
	}
	ctx.usesStaticInit = p.staticInit != ""
	p.globalDecl = globalVarsDecl(ctx, prog)
	p.globalInit, err = globalVarsInitCode(ctx, prog)
	if err != nil {
		return "", err
	}
	ctx.usesGlobalInit = p.globalInit != ""

	// genericsCode - typedef struct + функции для встроенных generic-
	// коллекций, использованных в программе - переиспользует
	// listCollectionCCode/stackCollectionCCode/queueCollectionCCode/
	// dictCollectionCCode (растущий массив/хеш-таблица) - IR не хранит
	// собственных сигнатур методов для них, MethodCallExpr уже несёт всё
	// нужное для вызова, эта функция только про C-текст самого типа.
	//
	// genericsCodeAfterCallables - ОТДЕЛЬНАЯ группа для коллекций, чей
	// элемент/ключ - "Вызываемый" (например, "Список<Вызываемый(Запрос):
	// Ответ>" - таблица маршрутов): C-структура сигнатуры (rech_C_...)
	// несёт функцию/параметры ПО ЗНАЧЕНИЮ, значит должна быть уже объявлена
	// раньше typedef такой коллекции - обратный порядок относительно
	// обычных genericsCode выше (примитив как элемент не заставляет
	// коллекцию ждать ничего, кроме себя самой) - эмитится позже,
	// после callableTypedefs (см. её появление в sb ниже).
	//
	// genericsCodeAfterEntities - ЕЩЁ ОДНА отдельная группа: коллекция, чей
	// элемент - настоящая ПОЛЬЗОВАТЕЛЬСКАЯ сущность (entities[...] != nil -
	// тот же самый признак "настоящая сущность, не generic-псевдо-сущность
	// вроде Список<T>", которым уже пользуется nullablesAfterTypedefs ниже
	// для того же класса проблемы - "?ИмяСущности") - анонимный `typedef
	// struct {...} rech_Имя;` сущности не forward-declarable в C, значит
	// коллекция с сущностью-элементом обязана идти СТРОГО ПОСЛЕ typedef
	// этой сущности. internal/semantic.collectEntities взамен запрещает
	// такой коллекции быть полем другой сущности/структуры (иначе
	// понадобился бы полный топологический порядок typedef'ов вперемешку с
	// сущностями, а не фиксированный порядок бакетов) - только локальная
	// переменная/параметр/результат функции, поэтому единственное, что эта
	// группа обязана видеть заранее - ВСЕ typedefs/typedefsAfterCallables
	// (обе группы сущностей) - см. её появление в sb ниже, сразу после
	// typedefsAfterCallables.
	usesGenerics := len(prog.Generics) > 0
	// hasStructTargets - здесь, потому что нужна для ctx.includesStringH
	// (см. его package doc).
	hasStructTargets := len(prog.ParseTargets) > 0 || len(prog.SerializeTargets) > 0 || len(prog.XMLParseTargets) > 0 || len(prog.XMLSerializeTargets) > 0 || len(prog.YAMLParseTargets) > 0 || len(prog.YAMLSerializeTargets) > 0 || len(prog.ProtobufParseTargets) > 0 || len(prog.ProtobufSerializeTargets) > 0
	genericByName := make(map[string]ir.GenericInstantiation, len(prog.Generics))
	for _, g := range prog.Generics {
		genericByName[g.Name] = g
	}
	for _, g := range prog.Generics {
		dest := &p.genericsCode
		// Элемент "?Тип" ждёт свою обёртку, а та - то же, что и сам Тип
		// (группы nullablesCode/nullablesAfterTypedefs/nullablesAfterCallables
		// ниже) - бакет выбирается по внутреннему типу.
		elemOrder := g.ElemType
		if elemOrder.Kind == ir.KindNullable {
			elemOrder = ctx.nullableInner[elemOrder.Entity]
		}
		switch {
		case elemOrder.Kind == ir.KindCallable || g.KeyType.Kind == ir.KindCallable:
			dest = &p.genericsCodeAfterCallables
		case genericNeedsEntities(ctx, entities, genericByName, g):
			dest = &p.genericsCodeAfterEntities
		}
		elemC := fromIRType(g.ElemType).cType(ctx)
		// rech_new_<...> - конструктор "новый Список<T>()" и т. п.
		// (generateIRNewExpr, ctx.entityIsRef теперь true и для
		// generic-инстанциаций - см. её package doc) - СРАЗУ после
		// typedef/методов самой коллекции (тот же dest, что и у
		// genericsCode/genericsCodeAfterCallables вообще - конструктору
		// нужен уже готовый typedef для sizeof()), но ДО NeedsListLiteral
		// ниже - у "Список" listLiteralCCode сама вызывает этот
		// конструктор внутри своего тела (см. её package doc), значит
		// должна идти строго после него в тексте (C - без forward-
		// declaration в пределах одного dest, функция должна быть уже
		// объявлена/определена к месту вызова).
		switch g.Template {
		case "Список":
			structC := mangleType(g.Name)
			dest.WriteString(collections.ListCollectionCode(elemC, structC,
				mangleMethod(g.Name, "добавить"), mangleMethod(g.Name, "получить"), mangleMethod(g.Name, "установить"),
				mangleMethod(g.Name, "удалить"), mangleMethod(g.Name, "длина"), mangleMethod(g.Name, "пусто"),
				mangleMethod(g.Name, "первый"), mangleMethod(g.Name, "последний"), escapeCString(ctx.display(rtmsg.IndexOutOfRange(g.Name)))))
			dest.WriteString(collections.GenericCtorCode(structC, mangleCtor(g.Name)))
			if g.Equatable {
				dest.WriteString(listEqualCCode(ctx, g))
			}
			if g.NeedsSafeIndex {
				p.indexSafeGetCode.WriteString(collections.ListIndexSafeGetCode(mangleType(g.Name), mangleType(ir.NullableOf(g.ElemType).String()), g.ElemType.Kind == ir.KindNullable))
			}
			if g.NeedsListLiteral {
				dest.WriteString(collections.ListLiteralCode(mangleType(g.Name), elemC, mangleCtor(g.Name)))
			}
		case "Стопка":
			structC := mangleType(g.Name)
			dest.WriteString(collections.StackCollectionCode(elemC, structC,
				mangleMethod(g.Name, "положить"), mangleMethod(g.Name, "снять"), mangleMethod(g.Name, "верх"),
				mangleMethod(g.Name, "длина"), mangleMethod(g.Name, "пусто"), escapeCString(ctx.display(rtmsg.EmptyStackOp(g.Name)))))
			dest.WriteString(collections.GenericCtorCode(structC, mangleCtor(g.Name)))
			writeToListCode(&p.toListCode, p.generics, "stack", g, "значения", g.ElemType)
		case "Очередь":
			structC := mangleType(g.Name)
			dest.WriteString(collections.QueueCollectionCode(elemC, structC,
				mangleMethod(g.Name, "добавить"), mangleMethod(g.Name, "извлечь"), mangleMethod(g.Name, "первый"),
				mangleMethod(g.Name, "длина"), mangleMethod(g.Name, "пусто"), escapeCString(ctx.display(rtmsg.EmptyQueueOp(g.Name)))))
			dest.WriteString(collections.GenericCtorCode(structC, mangleCtor(g.Name)))
			writeToListCode(&p.toListCode, p.generics, "queue", g, "значения", g.ElemType)
		case "Словарь":
			keyC := fromIRType(g.KeyType).cType(ctx)
			isStringKey := g.KeyType.Kind == ir.KindString
			if isStringKey {
				ctx.usesDictString = true
			}
			structC := mangleType(g.Name)
			dest.WriteString(collections.DictCollectionCode(keyC, elemC, structC,
				mangleMethod(g.Name, "установить"), mangleMethod(g.Name, "получить"), mangleMethod(g.Name, "содержит"),
				mangleMethod(g.Name, "удалить"), mangleMethod(g.Name, "длина"), mangleMethod(g.Name, "пусто"),
				escapeCString(ctx.display(rtmsg.DictKeyNotFound(g.Name))), isStringKey))
			dest.WriteString(collections.GenericCtorCode(structC, mangleCtor(g.Name)))
			writeToListCode(&p.toListCode, p.generics, "dictKeys", g, "ключи", g.KeyType)
			writeToListCode(&p.toListCode, p.generics, "dictValues", g, "значения", g.ElemType)
			if g.Equatable {
				dest.WriteString(dictEqualCCode(ctx, g))
			}
			if g.NeedsSafeIndex {
				p.indexSafeGetCode.WriteString(collections.DictIndexSafeGetCode(mangleType(g.Name), keyC, mangleType(ir.NullableOf(g.ElemType).String()), g.ElemType.Kind == ir.KindNullable))
			}
		case "Множество":
			ctx.usesDictString = ctx.usesDictString || g.KeyType.Kind == ir.KindString
			dest.WriteString(setCollectionCode(ctx, g))
			writeToListCode(&p.toListCode, p.generics, "dictKeys", g, "значения", g.KeyType)
		default:
			return "", fmt.Errorf("неизвестный generic-шаблон %q", g.Template)
		}
	}

	// nullablesCode/nullablesAfterTypedefs - typedef struct + функции
	// (обернуть/пусто/развернуть/??) для каждого конкретного "?Тип",
	// встретившегося в программе - тем же принципом, что genericsCode выше,
	// но по prog.Nullables. Разбито на ДВЕ группы по порядку эмита:
	// "?Целое"/"?Список<T>" и т.п. (внутренний тип - примитив/generic-
	// коллекция, entities[...] здесь пусто - Generics живут в отдельном
	// списке) нужны РАНЬШЕ typedefs сущностей (сущность может нести
	// nullable-поле по значению - тот же класс проблемы, что у genericsCode/
	// typedefs; "?Список<T>" при этом и так уже позже genericsCode, где
	// определён сам Список<T>), а "?ИмяСущности" (настоящая, объявленная
	// сущность) - НАОБОРОТ, ПОЗЖЕ (обёртка ссылается на C-typedef самой
	// сущности, mangleType(entity), который ещё не объявлен раньше
	// typedefs). Использует rech_panic (usesNullables ниже участвует в
	// условии panicPrototypes).
	//
	// nullablesAfterCallables - третья группа, "?Вызываемый(...)": обёртка
	// хранит {fn, env} по значению, typedef сигнатуры обязан быть раньше
	// (callableTypedefs). Для сигнатуры из callableTypedefsAfterEntities
	// (lateCallables) - nullablesAfterLateCallables, после неё.
	lateCallables := map[string]bool{}
	for _, sig := range prog.Callables {
		if callableNeedsEntityCollections(sig, entityCollections) {
			lateCallables[sig.Name] = true
		}
	}
	usesNullables := len(prog.Nullables) > 0
	for _, n := range prog.Nullables {
		elemC := fromIRType(n.Inner).cType(ctx)
		code := collections.NullableCode(mangleType(n.Name), elemC, escapeCString(rtmsg.NullAccess))
		if n.Inner.Kind == ir.KindCallable && lateCallables[n.Inner.Entity] {
			p.nullablesAfterLateCallables.WriteString(code)
		} else if n.Inner.Kind == ir.KindCallable {
			p.nullablesAfterCallables.WriteString(code)
		} else if n.Inner.Kind == ir.KindEntity && entities[n.Inner.Entity] != nil {
			if !entityNullablesEmitted[n.Name] {
				p.nullablesAfterTypedefs.WriteString(code)
			}
		} else {
			p.nullablesCode.WriteString(code)
		}
	}

	// callableTypedefs - C-структуры {указатель на функцию, указатель на
	// окружение замыкания} для каждой сигнатуры "Вызываемый", встретившейся
	// в программе (prog.Callables - уже полный список, собранный
	// internal/semantic, без ленивого "по первому использованию", в
	// отличие от funcRefTrampolines/lambdaFuncsEmitted ниже) - см.
	// internal/backend/cbackend/callable.go.
	//
	// callableTypedefsAfterEntities - ОТДЕЛЬНАЯ группа для сигнатуры,
	// параметр/результат которой сам - generic-коллекция с сущностью-
	// элементом (entityCollections выше, например "Вызываемый(Список<T>)" у
	// generic-функции чанкования БД, examples/бд/чанкование.rech): `fn`
	// принимает указатель на её C-структуру, значит typedef коллекции
	// обязан существовать РАНЬШЕ - обратный порядок относительно обычных
	// callableTypedefs (примитив/сама сущность параметром не заставляет
	// сигнатуру ждать ничего, кроме себя самой) - эмитится позже, после
	// genericsCodeAfterEntities (см. её появление в sb ниже).
	for _, sig := range prog.Callables {
		dest := &p.callableTypedefs
		if lateCallables[sig.Name] {
			dest = &p.callableTypedefsAfterEntities
		}
		dest.WriteString(callableStructTypedef(ctx, sig))
	}

	// showFuncs - функции показа ("показать") для каждой сущности и
	// generic-коллекции программы - заполняется НИЖЕ, после генерации тел
	// (body), а не здесь - см. package doc там. showProtos - их прототипы
	// (та же роль, что и у protos ниже для методов/конструкторов, но
	// эмитируется в СВОЙ, более ранний блок sb - см. её появление там: protos
	// сам заполняется/сбрасывается позже, ПОСЛЕ showFuncs).
	// structEqFuncs/structEqProtos - тот же принцип, что и showFuncs/
	// showProtos выше (заполняются НИЖЕ, после генерации тел - ctx.
	// usesStructEq взводится "==" структуры внутри них, см. struct_eq.go).

	if ctx.usesMutex {
		// Прототипы - не только определения (mutexRuntimeCode, ниже, в
		// builder "ctors") - "Блокировка" эмитится в out.Entities поздно
		// (internal/semantic/analyzer.go, buildIR - после тел всех
		// функций/методов программы), поэтому код, использующий её РАНЬШЕ
		// по файлу, не может полагаться на текстовый порядок определений,
		// как обычные сущности - только на эти прототипы.
		p.protos.WriteString(syncprim.MutexPrototypes(mangleType(syncprim.MutexEntityName), mangleCtor(syncprim.MutexEntityName),
			mangleMethod(syncprim.MutexEntityName, "захватить"), mangleMethod(syncprim.MutexEntityName, "освободить")))
	}
	if ctx.usesSemaphore {
		// Та же причина, что у mutexPrototypes выше - "Семафор" тоже может
		// добавиться в out.Entities поздно относительно кода, который её
		// использует.
		p.protos.WriteString(syncprim.SemaphorePrototypes(mangleType(syncprim.SemaphoreEntityName), mangleCtor(syncprim.SemaphoreEntityName),
			mangleMethod(syncprim.SemaphoreEntityName, "захватить"), mangleMethod(syncprim.SemaphoreEntityName, "освободить")))
	}
	if ctx.usesDBTransaction {
		// Та же причина, что у mutexPrototypes/semaphorePrototypes выше.
		p.protos.WriteString(dbtxPrototypes())
	}
	for _, ent := range prog.Entities {
		for _, m := range ent.Methods {
			if m.IsAbstract {
				// Абстрактный метод (нет тела) - вызвать его напрямую по
				// мангл-имени нельзя, C-функции для него не существует -
				// см. package doc ir.Method.IsAbstract.
				continue
			}
			if m.IsStatic {
				fmt.Fprintf(&p.protos, "%s %s(%s);\n", cReturnTypeFor(ctx, m.HasReturn, m.ReturnType), methodCName(ctx, ent.Name, m.Name), cParamListIR(ctx, m.Params))
				continue
			}
			fmt.Fprintf(&p.protos, "%s%s %s(%s);\n", exportAttr(ctx, m.Exported), cReturnTypeFor(ctx, m.HasReturn, m.ReturnType), methodCName(ctx, ent.Name, m.Name), cMethodParamListIR(ctx, ent.Name, m.Params))
		}
		// Прототипы rech_init_X/rech_new_X - тем же принципом, что и у
		// методов выше: сущность, эмитированная в prog.Entities поздно
		// (например, системная "Исключение" - см. package doc buildIR,
		// internal/semantic/analyzer.go), не может полагаться на текстовый
		// порядок определений, если её конструктор вызван РАНЬШЕ по файлу -
		// как напрямую ("новый X(...)"), так и через "родитель(...)" в
		// конструкторе пользовательского наследника. mutex/семафор/транзакция -
		// отдельными mutexPrototypes()/semaphorePrototypes()/dbtxPrototypes()
		// выше, здесь не участвуют (у "Транзакция" вдобавок нет вообще
		// никакого конструктора - см. internal/semantic/expr.go,
		// analyzeNewExpr, IsTransaction).
		if !ent.IsStruct && !ent.IsMutex && !ent.IsSemaphore && !ent.IsTransaction {
			ctorParams := []ir.Param(nil)
			if ent.Ctor != nil {
				ctorParams = ent.Ctor.Params
			}
			fmt.Fprintf(&p.protos, "static void %s(%s);\n", mangleCtorInit(ent.Name), cMethodParamListIR(ctx, ent.Name, ctorParams))
			ctorExported := ctx.exportedCtors[ent.Name]
			ctorStatic := "static "
			if ctorExported {
				ctorStatic = ""
			}
			fmt.Fprintf(&p.protos, "%s%s%s *%s(%s);\n", ctorStatic, exportAttr(ctx, ctorExported), entityCName(ctx, ent.Name), ctorCName(ctx, ent.Name), cParamListIR(ctx, ctorParams))
		}
	}
	hasEntryPoint := false
	for _, fn := range prog.Functions {
		if fn.Name == entryPointName {
			hasEntryPoint = true
			continue
		}
		fmt.Fprintf(&p.protos, "%s%s %s(%s);\n", exportAttr(ctx, fn.Exported), cReturnTypeFor(ctx, fn.HasReturn, fn.ReturnType), funcCName(ctx, fn.Name), cParamListIR(ctx, fn.Params))
	}
	if !libMode && !hasEntryPoint {
		return "", semantic.MissingEntryPoint()
	}

	for _, ent := range prog.Entities {
		for _, m := range ent.Methods {
			if m.IsAbstract {
				continue
			}
			mCode, err := generateIRMethod(ctx, ent.Name, m)
			if err != nil {
				return "", fmt.Errorf("сущность %q: метод %q: %w", ent.Name, m.Name, err)
			}
			p.body.WriteString(mCode)
		}
	}
	for _, fn := range prog.Functions {
		fnCode, err := generateIRFunction(ctx, fn)
		if err != nil {
			return "", fmt.Errorf("функция %q: %w", fn.Name, err)
		}
		p.body.WriteString(fnCode)
	}

	// ctx.usesHTTP2 => ctx.usesSockets: рантайм HTTP/2 (http2.go)
	// эмитируется одним блоком и сам зовёт accept()/recv()/setsockopt(),
	// а сетевые заголовки подключаются только при usesSockets. Программа
	// может работать с уже открытой сессией (grpc_*/http2_открыть_поток,
	// например клиентская обёртка "rech proto" в библиотеке), ни разу не
	// открывая её сама.
	if ctx.usesHTTP2 {
		ctx.usesSockets = true
	}

	// ctx.includesStringH/includesStdlibH/includesMathH - вычислены только
	// теперь, тела выше (ctx.usesMemcpy/usesCast/usesRandom/... - и то, что
	// ниже собирает "#include <...>", ir_generator.go, sb) - единственное
	// место, где эти флаги взводятся, поэтому раньше их не узнать.
	// Точки входа внешних байт в Строку - используют strutil.TextCode.
	ctx.usesText = ctx.usesText || ctx.usesFileIO || ctx.usesConsoleInput || ctx.usesByteStringConv || ctx.usesBytesIO || ctx.usesSockets || ctx.usesEnv || ctx.usesSubprocess || prog.UsesDB || ctx.usesHTTP || ctx.usesHTTPServer || ctx.usesHTTP2 || ctx.usesMultipart || ctx.usesUDPDatagram || ctx.usesCrypto || ctx.usesAES || hasStructTargets || ctx.usesQueryParams
	ctx.includesStringH = ctx.usesText || ctx.usesConcat || ctx.usesStrCmp || ctx.usesConsoleInput || ctx.usesFileIO || ctx.usesSockets || ctx.usesCast || ctx.usesMemcpy || ctx.usesDictString || ctx.usesQueryParams || ctx.usesCookies || ctx.usesStringOps || ctx.usesStringText || ctx.usesCrypto || ctx.usesEnv || ctx.usesExceptions || ctx.usesStringSplit || ctx.usesRegex || ctx.usesHTTPHeaders || ctx.usesHTTPHeaderValues || ctx.usesColor || ctx.usesSubprocess || ctx.usesCwd || hasStructTargets || prog.UsesReflection || ctx.usesTZ || ctx.usesDateParse
	// usesNullables/prog.UsesReflection - те же два условия, что у panicGate
	// (ниже) сверх её собственных: panicGate решает, эмитить ли panicPrototypes
	// (безусловный exit(1)), includesStdlibH - подключать ли <stdlib.h>, где
	// exit() объявлен - расхождение между двумя списками значило "exit()
	// вызывается, а <stdlib.h> не подключён" (implicit-function-declaration
	// - GCC на Linux это лишь предупреждение, но Apple Clang - жёсткая
	// ошибка компиляции). usesNullables фактически истинен почти всегда -
	// встроенное "Исключение" безусловно регистрирует "?Целое" для поля
	// "код" (см. package doc systemExceptionFields), значит panicPrototypes (а
	// с ним и <stdlib.h>) эмитится в подавляющем большинстве программ, не
	// только там, где пользователь сам пишет "?Тип".
	ctx.includesStdlibH = ctx.usesText || ctx.usesConcat || usesGenerics || usesNullables || ctx.usesPanic || ctx.usesConsoleInput || ctx.usesFileIO || ctx.usesCast || ctx.usesExceptions || ctx.usesDateTime || ctx.usesColor || ctx.usesQueryParams || ctx.usesCookies || ctx.usesRandom || ctx.usesStringOps || ctx.usesStringText || ctx.usesCrypto || ctx.usesEnv || ctx.usesRegex || ctx.usesHTTPHeaders || ctx.usesHTTPHeaderValues || hasStructTargets || ctx.usesExit || ctx.usesTZ || ctx.usesHumanDate || prog.UsesReflection
	ctx.includesMathH = ctx.usesMath
	if len(prog.ExternFuncs) > 0 {
		p.protos.WriteString(externSymbolMacros)
	}
	for _, ext := range prog.ExternFuncs {
		protoStr, err := externPrototypeOfIR(ctx, ext)
		if err != nil {
			return "", err
		}
		p.protos.WriteString(protoStr)
	}

	// showFuncs строится только теперь, когда ctx.usesShow уже окончательно
	// известен (тела выше - единственное место, где "показать" реально
	// встречается и взводит его) - не раньше: у generateIRShowExpr есть
	// побочный эффект (ctx.usesCast = true для поля типа "Символ", см. её
	// package doc) - построй showFuncs заранее "на всякий случай" для
	// КАЖДОЙ сущности программы, этот эффект просочился бы в решение
	// "нужен ли #include <string.h>/<stdlib.h>" (оно принимается раньше,
	// см. ниже) даже для программы, которая "показать" не использует вовсе
	// - именно так и обнаружилось на практике (внешняя структура с полем
	// "Символ" молча тянула за собой чужой конфликтующий системный
	// заголовок в любой программе с "внешняя функция").
	if ctx.usesShow {
		// showProtos - "static void rech_show_...(...);" для КАЖДОЙ функции
		// показа программы, ДО единой их определений ниже - сущность может
		// нести generic-коллекцию ПОЛЕМ ("сотрудники: Список<Пользователь>",
		// см. TestAnalyzeCollectionEntityFieldAllowed), чья функция показа
		// зовёт rech_show_<Сущность>, а функция показа самой "Пользователь"
		// тоже может (рекурсивно, через ДРУГОЕ своё поле) звать
		// rech_show_<та же или другая коллекция> - настоящий цикл между
		// определениями, ЛЮБОЙ фиксированный порядок проходов его не
		// решает. Прототипы снимают вопрос порядка
		// полностью - как и у protos ниже для методов/конструкторов.
		for _, ent := range prog.Entities {
			paramType := entityCName(ctx, ent.Name)
			if ctx.entityIsRef(ent.Name) {
				paramType += " *"
			}
			fmt.Fprintf(&p.showProtos, "static void %s(%s);\n", showFuncName(ent.Name), paramType)
		}
		for _, g := range prog.Generics {
			fmt.Fprintf(&p.showProtos, "static void %s(%s *);\n", showFuncName(g.Name), mangleType(g.Name))
		}
		for _, g := range prog.Generics {
			p.showFuncs.WriteString(generateIRGenericShowFunc(ctx, g))
		}
		for _, ent := range prog.Entities {
			p.showFuncs.WriteString(generateIREntityShowFunc(ctx, ent))
		}
	}

	if len(ctx.structEqEntities) > 0 {
		// structEqProtos - прототип rech_struct_eq_... для КАЖДОЙ структуры
		// из ctx.structEqEntities (не всех prog.Entities - см. её package
		// doc), ДО единых определений ниже - та же причина, что и у
		// showProtos выше (вложенная "структура" полем - настоящий цикл
		// между определениями возможен). Перебор prog.Entities (не самого
		// ctx.structEqEntities) - только ради детерминированного порядка
		// вывода (порядок итерации по map в Go не гарантирован).
		for _, ent := range prog.Entities {
			if !ctx.structEqEntities[ent.Name] {
				continue
			}
			cName := entityCName(ctx, ent.Name)
			fmt.Fprintf(&p.structEqProtos, "static bool %s(%s, %s);\n", structEqFuncName(ent.Name), cName, cName)
		}
		for _, ent := range prog.Entities {
			if !ctx.structEqEntities[ent.Name] {
				continue
			}
			p.structEqFuncs.WriteString(generateIRStructEqFunc(ctx, ent))
		}
	}

	return assembleSource(ctx, prog, p)
}
