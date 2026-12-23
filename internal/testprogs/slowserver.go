package testprogs

import (
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/IlyaFeoktistov/Rech/internal/rtmsg"
)

// SlowHTTPServer - локальный HTTP-сервер, отвечающий "ok" через delay после
// получения запроса; возвращает порт. Закрывается в конце теста.
func SlowHTTPServer(t *testing.T, delay time.Duration) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				buf := make([]byte, 65536)
				_, _ = c.Read(buf)
				time.Sleep(delay)
				_, _ = c.Write([]byte("HTTP/1.1 200 OK\r\nContent-Length: 2\r\nConnection: close\r\n\r\nok"))
			}(c)
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port
}

// TimeoutProgram - программа "запрос" к порту port с двумя таймаутами:
// короче задержки сервера и длиннее.
func TimeoutProgram(port int) string {
	return strings.ReplaceAll(`использовать Запрос, запрос из стандарт/http

функция попробовать(таймаут: Целое)
{
    попытаться {
        переменная о = запрос(новый Запрос(адрес: "127.0.0.1", порт: ПОРТ, таймаут_мс: таймаут))
        вывести о.тело
    } поймать(е: ОшибкаСети) {
        вывести е.сообщение
    }
    вывести "|"
}

функция главная
{
    попробовать(150)
    попробовать(5000)
}
`, "ПОРТ", strconv.Itoa(port))
}

// TimeoutProgramWant - ожидаемый вывод TimeoutProgram.
var TimeoutProgramWant = rtmsg.HTTPTimedOut + "|ok|"
