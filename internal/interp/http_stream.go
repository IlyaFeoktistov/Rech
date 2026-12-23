package interp

import (
	"bufio"
	"io"
	"net/http/httputil"
	"strconv"
	"strings"

	"github.com/IlyaFeoktistov/Rech/internal/ir"
	"github.com/IlyaFeoktistov/Rech/internal/rtmsg"
	"github.com/IlyaFeoktistov/Rech/internal/textutf8"
)

// httpStreamFuncName - "запрос_потоком(запрос, обработчик): Ответ".
const httpStreamFuncName = "запрос_потоком"

// callbackBuiltins - встроенные функции, вызывающие пользовательский
// колбэк: им нужен канал ошибки ("выбросить" внутри колбэка - обычная
// error), которого нет у evalBuiltinCall.
var callbackBuiltins = map[string]func(in *Interp, args []Value, dbg *dbgThread) (Value, error){
	beginTransactionFuncName: func(in *Interp, args []Value, dbg *dbgThread) (Value, error) {
		return in.dbBeginTransaction(args[0].DB, args[1], dbg)
	},
	httpStreamFuncName: func(in *Interp, args []Value, dbg *dbgThread) (Value, error) {
		return in.httpRequestStream(args[0], args[1], dbg)
	},
}

// httpRequestStream - "запрос_потоком": тело ответа отдаётся обработчику
// порциями по мере прихода, без chunked-разметки и по границам символов
// UTF-8 (тот же контракт, что у cbackend, rech_http_request_stream). Ответ -
// код и заголовки, тело пустое.
func (in *Interp) httpRequestStream(req, callback Value, dbg *dbgThread) (Value, error) {
	conn := httpOpen(req)
	defer conn.Close()
	br := bufio.NewReader(conn)

	var head strings.Builder
	for {
		line, err := br.ReadString('\n')
		head.WriteString(line)
		if err != nil {
			throwRuntimeError(rtmsg.ErrorNetwork, "%s", timeoutOr(err, rtmsg.HTTPRecvFailed))
		}
		if line == "\r\n" || line == "\n" {
			break
		}
	}
	headers := strings.TrimSuffix(strings.TrimSuffix(head.String(), "\n"), "\r")
	headers = strings.TrimSuffix(strings.TrimSuffix(headers, "\n"), "\r")
	var code int64
	if _, rest, ok := strings.Cut(headers, " "); ok {
		code = parseLeadingInt(rest)
	}

	var body io.Reader = br
	if isChunkedHeaders([]byte(headers)) {
		body = httputil.NewChunkedReader(br)
	} else if n, ok := contentLength(headers); ok {
		body = io.LimitReader(br, n)
	}

	var pend []byte
	buf := make([]byte, 4096)
	emit := func(final bool) error {
		cut := len(pend)
		if !final {
			cut = len(pend) - textutf8.IncompleteTail(pend)
		}
		if cut == 0 {
			return nil
		}
		piece := stringValue(string(pend[:cut]))
		pend = append(pend[:0], pend[cut:]...)
		if callback.Callable == nil {
			return nil
		}
		_, err := callback.Callable.call([]Value{piece}, dbg)
		return err
	}
	for {
		n, err := body.Read(buf)
		if n > 0 {
			pend = append(pend, buf[:n]...)
			if cbErr := emit(false); cbErr != nil {
				return Value{}, cbErr
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			throwRuntimeError(rtmsg.ErrorNetwork, "%s", timeoutOr(err, rtmsg.HTTPRecvFailed))
		}
	}
	if err := emit(true); err != nil {
		return Value{}, err
	}
	return Value{Type: ir.EntityType("Ответ"), Obj: &entityObj{typeName: "Ответ", fields: map[string]Value{
		"код":       intValue(code),
		"заголовки": stringValue(headers),
		"тело":      stringValue(""),
	}}}, nil
}

// contentLength - значение заголовка Content-Length в блоке headers.
func contentLength(headers string) (int64, bool) {
	for _, line := range strings.Split(headers, "\n") {
		name, value, ok := strings.Cut(strings.TrimRight(line, "\r"), ":")
		if ok && strings.EqualFold(strings.TrimSpace(name), "Content-Length") {
			n, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
			return n, err == nil
		}
	}
	return 0, false
}
