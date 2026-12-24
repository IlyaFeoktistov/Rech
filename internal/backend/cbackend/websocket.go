package cbackend

import "github.com/IlyaFeoktistov/Rech/internal/backend/cbackend/runtime/websocket"

// websocketCFuncs - встроенная функция WebSocket -> C-функция рантайма
// (runtime/websocket); аргументы передаются как есть.
var websocketCFuncs = map[string]string{
	"открыть_websocket":         "rech_ws_open",
	"принять_websocket":         "rech_ws_accept",
	"websocket_отправить":       "rech_ws_send_text",
	"websocket_отправить_байты": "rech_ws_send_bytes",
	"websocket_получить":        "rech_ws_recv_text",
	"websocket_получить_байты":  "rech_ws_recv_bytes",
	"websocket_закрыть":         "rech_ws_close",
}

// websocketCode - C-рантайм WebSocket с именами этой программы.
func websocketCode() string {
	return websocket.Code(websocket.Names{
		WS: mangleType("ВебСокет"), Sock: mangleField("сокет"), Client: mangleField("клиент"),
		Req: mangleType("Запрос"), Addr: mangleField("адрес"), Port: mangleField("порт"), Path: mangleField("путь"),
		Headers: mangleField("заголовки"), Timeout: mangleField("таймаут_мс"),
		OptStr: mangleType("?Строка"), ByteList: mangleType(byteListType), OptBytes: mangleType("?" + byteListType),
		CatchFrame: catchFrameType, CatchTop: catchTopVar,
	})
}
