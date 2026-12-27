package testprogs

import (
	"bufio"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	rws "github.com/IlyaFeoktistov/Rech/internal/websocket"
	"golang.org/x/net/websocket"
)

// WebSocketClientWant / WebSocketServerWant - вывод программ
// "websocket/клиент.rech" и "websocket/сервер.rech".
const (
	WebSocketClientWant = "эхо: привет\n305\n40005\n10 байты\nзакрыто"
	WebSocketServerWant = "клиент закрыл соединение"
)

// WebSocketProgram - программа "websocket/<имя>.rech" с портом port.
func WebSocketProgram(t *testing.T, name string, port int) string {
	t.Helper()
	src, err := files.ReadFile("websocket/" + name + ".rech")
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(src), "ПОРТ", strconv.Itoa(port))
}

// WebSocketTLSProgram - "websocket/клиент.rech" по wss:// на port.
func WebSocketTLSProgram(t *testing.T, port int) string {
	t.Helper()
	return strings.ReplaceAll(WebSocketProgram(t, "клиент", port), `"ws://`, `"wss://`)
}

// WebSocketEchoServer - WebSocket-сервер на golang.org/x/net/websocket
// (независимая от Rech реализация): текст - ответ "эхо: <текст>", байты -
// те же байты, "пока" - закрытие соединения. Возвращает порт.
func WebSocketEchoServer(t *testing.T) int {
	t.Helper()
	srv := httptest.NewServer(echoHandler())
	t.Cleanup(srv.Close)
	return srv.Listener.Addr().(*net.TCPAddr).Port
}

// WebSocketEchoServerTLS - WebSocketEchoServer по TLS (wss://): порт и
// PEM-файл его сертификата (для SSL_CERT_FILE клиента).
func WebSocketEchoServerTLS(t *testing.T) (int, string) {
	t.Helper()
	srv := httptest.NewTLSServer(echoHandler())
	t.Cleanup(srv.Close)
	certFile := filepath.Join(t.TempDir(), "cert.pem")
	block := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	if err := os.WriteFile(certFile, block, 0o600); err != nil {
		t.Fatal(err)
	}
	return srv.Listener.Addr().(*net.TCPAddr).Port, certFile
}

func echoHandler() websocket.Server {
	return websocket.Server{
		Handshake: func(*websocket.Config, *http.Request) error { return nil },
		Handler: func(ws *websocket.Conn) {
			defer ws.Close()
			for {
				var msg frameMessage
				if err := frameCodec.Receive(ws, &msg); err != nil {
					return
				}
				if msg.payloadType == websocket.BinaryFrame {
					if websocket.Message.Send(ws, msg.data) != nil {
						return
					}
					continue
				}
				if string(msg.data) == "пока" {
					return
				}
				if websocket.Message.Send(ws, "эхо: "+string(msg.data)) != nil {
					return
				}
			}
		},
	}
}

// FreePort - свободный TCP-порт на 127.0.0.1.
func FreePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

// WebSocketClient - клиент golang.org/x/net/websocket к Rech-серверу на
// port (ждёт, пока сервер начнёт слушать): "привет" и длинный текст;
// ответы (длинный - числом символов), затем закрытие. Вызывается в
// отдельной горутине, поэтому ошибка - результатом, не t.Fatal.
func WebSocketClient(port int) ([]string, error) {
	url := "ws://127.0.0.1:" + strconv.Itoa(port) + "/"
	var ws *websocket.Conn
	var err error
	for range 200 {
		if ws, err = websocket.Dial(url, "", "http://127.0.0.1/"); err == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err != nil {
		return nil, err
	}
	defer ws.Close()
	var got []string
	for _, msg := range []string{"привет", strings.Repeat("ж", 70000)} {
		if err := websocket.Message.Send(ws, msg); err != nil {
			return got, err
		}
		var reply string
		if err := websocket.Message.Receive(ws, &reply); err != nil {
			return got, err
		}
		if len(reply) > 40 {
			reply = strconv.Itoa(len([]rune(reply)))
		}
		got = append(got, reply)
	}
	return got, nil
}

// WebSocketClientResult - результат WebSocketClient.
type WebSocketClientResult struct {
	Replies []string
	Err     error
}

// StartWebSocketClient - WebSocketClient в горутине.
func StartWebSocketClient(port int) <-chan WebSocketClientResult {
	ch := make(chan WebSocketClientResult, 1)
	go func() {
		replies, err := WebSocketClient(port)
		ch <- WebSocketClientResult{replies, err}
	}()
	return ch
}

// WebSocketClientReplies - ожидаемые ответы Rech-сервера клиенту.
var WebSocketClientReplies = []string{"эхо: привет", "70005"}

// frameMessage - сообщение вместе с типом кадра (websocket.Message его не
// сообщает).
type frameMessage struct {
	data        []byte
	payloadType byte
}

var frameCodec = websocket.Codec{
	Unmarshal: func(data []byte, payloadType byte, v any) error {
		m := v.(*frameMessage)
		m.data, m.payloadType = data, payloadType
		return nil
	},
}

// WebSocketFragmentsWant - вывод "websocket/фрагменты.rech".
const WebSocketFragmentsWant = "фрагмент\nзакрыто"

// WebSocketRawServer - сервер с рукопожатием и кадрами вручную (пакет
// internal/websocket): ждёт заголовок X-Проверка, шлёт ping, сообщение
// двумя фрагментами (кадр продолжения), закрытие. В канал - ошибка, если
// клиент не ответил pong с той же нагрузкой или ответным закрытием.
func WebSocketRawServer(t *testing.T) (int, <-chan error) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	done := make(chan error, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			done <- err
			return
		}
		defer c.Close()
		done <- serveRawWebSocket(c)
	}()
	return ln.Addr().(*net.TCPAddr).Port, done
}

func serveRawWebSocket(c net.Conn) error {
	_ = c.SetDeadline(time.Now().Add(20 * time.Second))
	r := bufio.NewReader(c)
	var head strings.Builder
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return err
		}
		head.WriteString(line)
		if line == "\r\n" {
			break
		}
	}
	key, custom := "", false
	for _, line := range strings.Split(head.String(), "\r\n") {
		name, value, _ := strings.Cut(line, ":")
		switch strings.ToLower(strings.TrimSpace(name)) {
		case "sec-websocket-key":
			key = strings.TrimSpace(value)
		case "x-проверка":
			custom = strings.TrimSpace(value) == "да"
		}
	}
	if !custom {
		return fmt.Errorf("нет заголовка X-Проверка в запросе:\n%s", head.String())
	}
	fmt.Fprintf(c, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n", rws.AcceptKey(key))

	frames := [][]byte{
		{0x89, 0x02, 'h', 'i'}, // ping "hi"
	}
	first, second := []byte("фраг"), []byte("мент")
	frames = append(frames, append([]byte{0x01, byte(len(first))}, first...))   // текст без FIN
	frames = append(frames, append([]byte{0x80, byte(len(second))}, second...)) // продолжение с FIN
	frames = append(frames, []byte{0x88, 0x02, 0x03, 0xE8})                     // закрытие 1000
	for _, f := range frames {
		if _, err := c.Write(f); err != nil {
			return err
		}
	}

	ws := &rws.Conn{R: r, W: io.Discard}
	gotPong, gotClose := false, false
	for !gotClose {
		fin, op, payload, err := ws.ReadFrame()
		if err != nil {
			return fmt.Errorf("ответ клиента: %w (pong %v)", err, gotPong)
		}
		switch {
		case op == rws.OpPong && fin && string(payload) == "hi":
			gotPong = true
		case op == rws.OpClose:
			gotClose = true
		default:
			return fmt.Errorf("неожиданный кадр %x %q", op, payload)
		}
	}
	if !gotPong {
		return fmt.Errorf("клиент не ответил pong")
	}
	return nil
}

// WebSocketNotUpgradeResponses - сырые ответы "websocket/не_апгрейд.rech"
// на два обычных GET-запроса (каждый - отдельным соединением): 400 после
// пойманной ОшибкаСети из "принять_websocket", затем обычный 200.
var WebSocketNotUpgradeResponses = []string{
	"HTTP/1.1 400 Bad Request\r\nConnection: keep-alive\r\nContent-Length: 14\r\n\r\nне websocket",
	"HTTP/1.1 200 OK\r\nConnection: keep-alive\r\nContent-Length: 12\r\n\r\nпривет",
}

// WebSocketNotUpgradeWant - вывод "websocket/не_апгрейд.rech".
const WebSocketNotUpgradeWant = "готово"

// StartPlainHTTPClient - n обычных GET-запросов к port, каждый отдельным
// соединением (ждёт, пока сервер начнёт слушать); в канал - сырые ответы,
// прочитанные до закрытия соединения сервером.
func StartPlainHTTPClient(port, n int) <-chan WebSocketClientResult {
	ch := make(chan WebSocketClientResult, 1)
	go func() {
		var got []string
		addr := "127.0.0.1:" + strconv.Itoa(port)
		for range n {
			var c net.Conn
			var err error
			for range 200 {
				if c, err = net.Dial("tcp", addr); err == nil {
					break
				}
				time.Sleep(50 * time.Millisecond)
			}
			if err != nil {
				ch <- WebSocketClientResult{got, err}
				return
			}
			_ = c.SetDeadline(time.Now().Add(20 * time.Second))
			_, err = io.WriteString(c, "GET / HTTP/1.1\r\nHost: 127.0.0.1\r\n\r\n")
			var raw []byte
			if err == nil {
				raw, err = io.ReadAll(c)
			}
			c.Close()
			if err != nil {
				ch <- WebSocketClientResult{got, err}
				return
			}
			got = append(got, string(raw))
		}
		ch <- WebSocketClientResult{got, nil}
	}()
	return ch
}
