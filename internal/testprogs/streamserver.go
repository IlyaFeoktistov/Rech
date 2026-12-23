package testprogs

import (
	"bufio"
	"fmt"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"
)

// StreamHTTPServer - локальный HTTP-сервер для "запрос_потоком": путь
// "/chunked" - chunked-ответ "привет, мир", где буква "р" разрезана между
// двумя кусками с паузой между ними;
// "/length" - ответ с Content-Length; "/close" - тело до закрытия
// соединения. Возвращает порт.
func StreamHTTPServer(t *testing.T) int {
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
			go serveStream(c)
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port
}

func serveStream(c net.Conn) {
	defer c.Close()
	line, err := bufio.NewReader(c).ReadString('\n')
	if err != nil {
		return
	}
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return
	}
	text := []byte("привет, мир")
	switch fields[1] {
	case "/chunked":
		fmt.Fprint(c, "HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\nConnection: close\r\n\r\n")
		// "р" - байты 2..3; первый кусок обрывается посреди неё.
		for _, part := range [][]byte{text[:3], text[3:9], text[9:]} {
			fmt.Fprintf(c, "%x\r\n%s\r\n", len(part), part)
			time.Sleep(50 * time.Millisecond)
		}
		fmt.Fprint(c, "0\r\n\r\n")
	case "/length":
		fmt.Fprintf(c, "HTTP/1.1 201 Created\r\nContent-Length: %d\r\n\r\n%s", len(text), text)
	default:
		fmt.Fprintf(c, "HTTP/1.1 200 OK\r\nConnection: close\r\n\r\n%s", text)
	}
}

// StreamProgram - программа "запрос_потоком" к порту port.
func StreamProgram(port int) string {
	return strings.ReplaceAll(`использовать Запрос, запрос_потоком из стандарт/http

функция загрузить(путь: Строка)
{
    Строка текст = ""
    Целое порций = 0
    переменная о = запрос_потоком(новый Запрос(адрес: "127.0.0.1", порт: ПОРТ, путь: путь), функция (кусок: Строка) [&текст, &порций] {
        текст += кусок
        порций++
    })
    вывести `+"`${путь} ${о.код} ${текст} ${порций > 0} ${о.тело.длина()}|`"+`
}

функция главная
{
    загрузить("/chunked")
    загрузить("/length")
    загрузить("/close")
    попытаться {
        запрос_потоком(новый Запрос(адрес: "127.0.0.1", порт: ПОРТ, путь: "/chunked"), функция (кусок: Строка) {
            выбросить новое Исключение("стоп")
        })
    } поймать(е: Исключение) {
        вывести `+"`${е.сообщение}`"+`
    }
}
`, "ПОРТ", strconv.Itoa(port))
}

// StreamProgramWant - ожидаемый вывод StreamProgram.
const StreamProgramWant = "/chunked 200 привет, мир истина 0|/length 201 привет, мир истина 0|/close 200 привет, мир истина 0|стоп"
