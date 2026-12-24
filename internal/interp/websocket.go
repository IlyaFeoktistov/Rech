package interp

import (
	"bufio"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/IlyaFeoktistov/Rech/internal/ir"
	"github.com/IlyaFeoktistov/Rech/internal/rtmsg"
	"github.com/IlyaFeoktistov/Rech/internal/websocket"
)

// websocketEntity - встроенная сущность WebSocket-соединения.
const websocketEntity = "ВебСокет"

// wsConn - сокет WebSocket-соединения: чтение идёт через буфер (байты,
// пришедшие вместе с ответом рукопожатия, не теряются), протокол - ws.
type wsConn struct {
	net.Conn
	r  *bufio.Reader
	ws *websocket.Conn
}

func (c *wsConn) Read(b []byte) (int, error) { return c.r.Read(b) }

// newWSConn - wsConn поверх conn, r - уже начатое чтение conn (или nil).
func newWSConn(conn net.Conn, r *bufio.Reader, client bool) *wsConn {
	if r == nil {
		r = bufio.NewReader(conn)
	}
	c := &wsConn{Conn: conn, r: r}
	c.ws = &websocket.Conn{R: c.r, W: conn, Client: client}
	return c
}

// websocketValue - значение "ВебСокет" над c.
func websocketValue(c *wsConn, client bool) Value {
	return Value{Type: ir.EntityType(websocketEntity), Obj: &entityObj{typeName: websocketEntity, fields: map[string]Value{
		"сокет":  {Type: ir.TypeSocket, Conn: c},
		"клиент": boolValue(client),
	}}}
}

// wsConnOf - wsConn поля "сокет" значения "ВебСокет".
func wsConnOf(v Value) *wsConn {
	c, ok := v.Obj.getField("сокет").Conn.(*wsConn)
	if !ok {
		panicRuntimeAs(rtmsg.PanicInvalidArgument, "%s", rtmsg.SocketWrongKind)
	}
	return c
}

// websocketOpen - "открыть_websocket(запрос)": подключение (TLS у
// "wss://"/"https://"), запрос Upgrade, проверка 101 и
// Sec-WebSocket-Accept. таймаут_мс ограничивает подключение и
// рукопожатие; дальше ожидание сообщений не ограничено (установить_таймаут
// на вс.сокет - ограничить).
func websocketOpen(req Value) Value {
	f := req.Obj.fields
	host, path, headers := f["адрес"].S, f["путь"].S, f["заголовки"].S
	port := f["порт"].I
	timeout := time.Duration(f["таймаут_мс"].I) * time.Millisecond
	secure := false
	for _, scheme := range []string{"wss://", "https://"} {
		if rest, ok := strings.CutPrefix(host, scheme); ok {
			host, secure = rest, true
		}
	}
	for _, scheme := range []string{"ws://", "http://"} {
		host = strings.TrimPrefix(host, scheme)
	}

	addr := net.JoinHostPort(host, strconv.FormatInt(port, 10))
	dialer := &net.Dialer{Timeout: timeout}
	var conn net.Conn
	var err error
	if secure {
		conn, err = (&tls.Dialer{NetDialer: dialer, Config: &tls.Config{ServerName: host}}).Dial("tcp", addr)
		if err != nil {
			throwRuntimeError(rtmsg.ErrorNetwork, "%s", tlsDialMessage(err))
		}
	} else if conn, err = dialer.Dial("tcp", addr); err != nil {
		throwRuntimeError(rtmsg.ErrorNetwork, "%s", dialMessage(err))
	}
	if timeout > 0 {
		_ = conn.SetDeadline(time.Now().Add(timeout))
	}

	key := websocket.NewKey()
	hdrSep := ""
	if headers != "" {
		hdrSep = "\r\n"
	}
	head := fmt.Sprintf("GET %s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n%s%s\r\n",
		path, hostHeader(host, port, secure), key, headers, hdrSep)
	if _, err := io.WriteString(conn, head); err != nil {
		_ = conn.Close()
		throwRuntimeError(rtmsg.ErrorNetwork, "%s", wsTimeoutOr(err, rtmsg.WSHandshakeTimedOut, rtmsg.WSHandshakeFailed))
	}

	r := bufio.NewReader(conn)
	var resp strings.Builder
	for {
		line, err := r.ReadString('\n')
		resp.WriteString(line)
		if err != nil {
			_ = conn.Close()
			throwRuntimeError(rtmsg.ErrorNetwork, "%s", wsTimeoutOr(err, rtmsg.WSHandshakeTimedOut, rtmsg.WSHandshakeFailed))
		}
		if line == "\r\n" || line == "\n" {
			break
		}
	}
	text := resp.String()
	status := ""
	if _, rest, ok := strings.Cut(text, " "); ok {
		status = rest
	}
	accept := wsHeader(text, "Sec-WebSocket-Accept")
	if !strings.HasPrefix(status, "101") || accept != websocket.AcceptKey(key) {
		_ = conn.Close()
		throwRuntimeError(rtmsg.ErrorNetwork, "%s", rtmsg.WSHandshakeFailed)
	}
	_ = conn.SetDeadline(time.Time{})
	return websocketValue(newWSConn(conn, r, true), true)
}

// hostHeader - значение заголовка Host: порт - только нестандартный для
// схемы (80 у ws, 443 у wss).
func hostHeader(host string, port int64, secure bool) string {
	if (secure && port == 443) || (!secure && port == 80) {
		return host
	}
	return net.JoinHostPort(host, strconv.FormatInt(port, 10))
}

// wsHeader - значение заголовка name ("" - нет).
func wsHeader(headers, name string) string {
	v := headerValue(headers, name)
	if v.Nullable == nil {
		return ""
	}
	return strings.TrimSpace(v.Nullable.S)
}

// websocketAccept - "принять_websocket(сокет, запрос)": ответ 101 на
// запрос Upgrade, прочитанный "принять_http".
func websocketAccept(sock, req Value) Value {
	if sock.Conn == nil {
		panicRuntimeAs(rtmsg.PanicInvalidArgument, "%s", rtmsg.SocketWrongKind)
	}
	headers := req.Obj.getField("заголовки").S
	key := wsHeader(headers, "Sec-WebSocket-Key")
	if !strings.EqualFold(wsHeader(headers, "Upgrade"), "websocket") || key == "" {
		throwRuntimeError(rtmsg.ErrorNetwork, "%s", rtmsg.WSNotUpgrade)
	}
	resp := "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " + websocket.AcceptKey(key) + "\r\n\r\n"
	if _, err := io.WriteString(sock.Conn, resp); err != nil {
		throwRuntimeError(rtmsg.ErrorNetwork, "%s", rtmsg.SocketSendFailed)
	}
	return websocketValue(newWSConn(sock.Conn, nil, false), false)
}

// websocketSend - "вс.отправить"/"вс.отправить_байты".
func websocketSend(v Value, op byte, payload []byte) {
	c := wsConnOf(v)
	if err := websocket.WriteFrame(c.Conn, op, payload, c.ws.Client); err != nil {
		throwRuntimeError(rtmsg.ErrorNetwork, "%s", rtmsg.SocketSendFailed)
	}
}

// websocketRecv - следующее сообщение; ok == false - соединение закрыто.
func websocketRecv(v Value) ([]byte, bool) {
	c := wsConnOf(v)
	applyDeadline(c.Conn, c)
	applyDeadline(c, c)
	_, data, err := c.ws.ReadMessage(rtmsg.WSMaxMessageBytes)
	switch {
	case err == nil:
		return data, true
	case errors.Is(err, websocket.ErrClosed), errors.Is(err, io.EOF):
		return nil, false
	case errors.Is(err, websocket.ErrProtocol):
		throwRuntimeError(rtmsg.ErrorNetwork, "%s", rtmsg.WSProtocolError)
	case errors.Is(err, websocket.ErrTooLarge):
		throwRuntimeError(rtmsg.ErrorNetwork, "%s", rtmsg.WSMessageTooLarge)
	default:
		throwRuntimeError(rtmsg.ErrorNetwork, "%s", wsTimeoutOr(err, rtmsg.WSTimedOut, rtmsg.WSRecvFailed))
	}
	return nil, false
}

// websocketClose - "вс.закрыть": кадр закрытия и закрытие сокета.
func websocketClose(v Value) {
	c := wsConnOf(v)
	_ = c.ws.Close()
	_ = c.Conn.Close()
}

// evalWebSocketBuiltin - встроенные функции WebSocket; ok == false - name
// не из них.
func evalWebSocketBuiltin(name string, args []Value) (Value, bool) {
	switch name {
	case "открыть_websocket":
		return websocketOpen(args[0]), true
	case "принять_websocket":
		return websocketAccept(args[0], args[1]), true
	case "websocket_отправить":
		websocketSend(args[0], websocket.OpText, []byte(args[1].S))
		return Value{}, true
	case "websocket_отправить_байты":
		websocketSend(args[0], websocket.OpBinary, bytesFromValue(args[1]))
		return Value{}, true
	case "websocket_получить":
		data, ok := websocketRecv(args[0])
		if !ok {
			return Value{Type: ir.NullableType(ir.TypeString)}, true
		}
		s := stringValue(string(data))
		return Value{Type: ir.NullableType(ir.TypeString), Nullable: &s}, true
	case "websocket_получить_байты":
		t := ir.NullableType(ir.EntityType("Список<Байт>"))
		data, ok := websocketRecv(args[0])
		if !ok {
			return Value{Type: t}, true
		}
		b := bytesValue(data)
		return Value{Type: t, Nullable: &b}, true
	case "websocket_закрыть":
		websocketClose(args[0])
		return Value{}, true
	}
	return Value{}, false
}

// wsTimeoutOr - timedOut при истёкшем ожидании, иначе msg.
func wsTimeoutOr(err error, timedOut, msg string) string {
	if isTimeout(err) {
		return timedOut
	}
	return msg
}
