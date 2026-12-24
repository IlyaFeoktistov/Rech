package rtmsg

// Ошибки WebSocket (ОшибкаСети) - общие для cbackend и interp.
const (
	// WSHandshakeFailed - сервер не ответил 101 или прислал неверный
	// Sec-WebSocket-Accept.
	WSHandshakeFailed = "открыть_websocket: сервер не согласился на WebSocket"
	// WSNotUpgrade - "принять_websocket" на запросе без заголовков
	// Upgrade: websocket и Sec-WebSocket-Key.
	WSNotUpgrade = "принять_websocket: запрос не просит WebSocket (нет Upgrade: websocket или Sec-WebSocket-Key)"
	// WSHandshakeTimedOut - подключение или рукопожатие не уложились в
	// Запрос.таймаут_мс.
	WSHandshakeTimedOut = "открыть_websocket: сервер не ответил за Запрос.таймаут_мс"
	// WSTimedOut - сообщение не пришло за время установить_таймаут сокета.
	WSTimedOut = "ВебСокет.получить: сообщение не пришло за время установить_таймаут"
	// WSRecvFailed - соединение оборвалось посреди кадра или чтение
	// не удалось.
	WSRecvFailed = "ВебСокет.получить: ошибка получения"
	// WSProtocolError - кадр нарушает RFC 6455 (неизвестный код операции,
	// управляющий кадр длиннее 125 байт или разбитый на части).
	WSProtocolError = "ВебСокет.получить: собеседник нарушил протокол WebSocket"
	// WSMessageTooLarge - сообщение длиннее WSMaxMessageBytes.
	WSMessageTooLarge = "ВебСокет.получить: сообщение больше 64 МиБ"
)

// WSMaxMessageBytes - предел длины одного принятого сообщения (защита
// памяти от собеседника, объявившего огромную длину).
const WSMaxMessageBytes = 64 << 20
