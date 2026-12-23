package interp

import (
	"errors"
	"net"
	"os"
	"time"

	"github.com/IlyaFeoktistov/Rech/internal/rtmsg"
)

// idleTimeoutConn - "Запрос.таймаут_мс": предел ожидания каждой операции
// чтения/записи, а не всего запроса (тот же смысл, что SO_RCVTIMEO/
// SO_SNDTIMEO у cbackend). timeout <= 0 - без предела.
type idleTimeoutConn struct {
	net.Conn
	timeout time.Duration
}

func (c *idleTimeoutConn) Read(b []byte) (int, error) {
	if c.timeout > 0 {
		_ = c.Conn.SetReadDeadline(time.Now().Add(c.timeout))
	}
	return c.Conn.Read(b)
}

func (c *idleTimeoutConn) Write(b []byte) (int, error) {
	if c.timeout > 0 {
		_ = c.Conn.SetWriteDeadline(time.Now().Add(c.timeout))
	}
	return c.Conn.Write(b)
}

// isTimeout - err - истёкшее ожидание.
func isTimeout(err error) bool {
	var ne net.Error
	return errors.Is(err, os.ErrDeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout())
}

// timeoutOr - rtmsg.HTTPTimedOut при истёкшем ожидании, иначе msg.
func timeoutOr(err error, msg string) string {
	if isTimeout(err) {
		return rtmsg.HTTPTimedOut
	}
	return msg
}

// dialMessage - текст ошибки подключения без TLS.
func dialMessage(err error) string { return timeoutOr(err, rtmsg.SocketConnectFailed) }
