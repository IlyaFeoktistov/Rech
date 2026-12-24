package semantic

import (
	"github.com/IlyaFeoktistov/Rech/internal/ir"
)

// websocketEntity - встроенная сущность WebSocket-соединения: результат
// "открыть_websocket" (клиент) и "принять_websocket" (сервер).
const websocketEntity = "ВебСокет"

// WebSocketFields - поля "ВебСокет": сокет соединения и сторона - клиент
// маскирует свои кадры, сервер - нет (RFC 6455, 5.3).
var WebSocketFields = []ir.Field{
	{Name: "сокет", Type: ir.TypeSocket},
	{Name: "клиент", Type: ir.TypeBool},
}

// websocketFuncNames - встроенные функции WebSocket: при вызове любой из
// них регистрируются типы их сигнатур (registerWebSocketTypesOnCall).
var websocketFuncNames = map[string]bool{
	"открыть_websocket":         true,
	"принять_websocket":         true,
	"websocket_отправить":       true,
	"websocket_отправить_байты": true,
	"websocket_получить":        true,
	"websocket_получить_байты":  true,
	"websocket_закрыть":         true,
}

// registerWebSocketFuncs регистрирует "ВебСокет" и функции WebSocket:
//   - "открыть_websocket(запрос: Запрос): ВебСокет" - клиент: адрес
//     "ws://"/"wss://", порт, путь, заголовки и таймаут - из Запрос;
//   - "принять_websocket(сокет: Сокет, запрос: Запрос): ВебСокет" - сервер:
//     ответ 101 на запрос, уже прочитанный "принять_http";
//   - отправить/получить текст и байты, закрыть. "получить" - следующее
//     сообщение (текстовое или двоичное), Ничто - соединение закрыто.
func registerWebSocketFuncs(entities map[string]entitySig, funcs map[string]funcSig) {
	registerHTTPEntity(entities, websocketEntity, WebSocketFields)
	ws := ir.EntityType(websocketEntity)
	bytes := ir.EntityType(byteListType)
	funcs["открыть_websocket"] = funcSig{Params: []ir.Type{ir.EntityType("Запрос")}, ReturnType: ws, HasReturn: true}
	funcs["принять_websocket"] = funcSig{Params: []ir.Type{ir.TypeSocket, ir.EntityType("Запрос")}, ReturnType: ws, HasReturn: true}
	funcs["websocket_отправить"] = funcSig{Params: []ir.Type{ws, ir.TypeString}}
	funcs["websocket_отправить_байты"] = funcSig{Params: []ir.Type{ws, bytes}}
	funcs["websocket_получить"] = funcSig{Params: []ir.Type{ws}, ReturnType: ir.NullableType(ir.TypeString), HasReturn: true}
	funcs["websocket_получить_байты"] = funcSig{Params: []ir.Type{ws}, ReturnType: ir.NullableType(bytes), HasReturn: true}
	funcs["websocket_закрыть"] = funcSig{Params: []ir.Type{ws}}
}

// registerWebSocketTypesOnCall - типы сигнатур функций WebSocket
// ("?Строка", "Список<Байт>", "?Список<Байт>", "?Сокет" - рантайм сокетов)
// лениво, при вызове; resolveTypeName идемпотентен.
func registerWebSocketTypesOnCall(entities map[string]entitySig, methods map[string]map[string]funcSig, aliases map[string]string, interfaces map[string]interfaceSig, enums map[string]map[string]int64) error {
	for _, name := range []string{"?Строка", byteListType, "?" + byteListType, "?Сокет"} {
		if _, err := resolveTypeName(entities, methods, aliases, interfaces, enums, name); err != nil {
			return err
		}
	}
	return nil
}
