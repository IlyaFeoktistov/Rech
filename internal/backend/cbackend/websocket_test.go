package cbackend

import (
	"slices"
	"testing"

	"github.com/IlyaFeoktistov/Rech/internal/testprogs"
)

// Rech-клиент против сервера golang.org/x/net/websocket.
func TestWebSocketClientAgainstIndependentServer(t *testing.T) {
	port := testprogs.WebSocketEchoServer(t)
	src := generateFromSrc(t, testprogs.WebSocketProgram(t, "клиент", port))
	if got := runGeneratedC(t, src, "-lssl", "-lcrypto"); got != testprogs.WebSocketClientWant {
		t.Fatalf("получено:\n%s\nожидалось:\n%s", got, testprogs.WebSocketClientWant)
	}
}

// Rech-сервер против клиента golang.org/x/net/websocket.
func TestWebSocketServerAgainstIndependentClient(t *testing.T) {
	port := testprogs.FreePort(t)
	src := generateFromSrc(t, testprogs.WebSocketProgram(t, "сервер", port))
	client := testprogs.StartWebSocketClient(port)
	got := runGeneratedC(t, src, "-lssl", "-lcrypto")
	res := <-client
	if res.Err != nil {
		t.Fatalf("клиент: %v", res.Err)
	}
	if !slices.Equal(res.Replies, testprogs.WebSocketClientReplies) {
		t.Fatalf("ответы сервера: %q, ожидалось %q", res.Replies, testprogs.WebSocketClientReplies)
	}
	if got != testprogs.WebSocketServerWant {
		t.Fatalf("вывод сервера: %q", got)
	}
}

// wss:// - тот же клиент по TLS; сертификат тестового сервера - через
// SSL_CERT_FILE, имя сервера - IP-адрес (сверяется с IP в сертификате).
func TestWebSocketClientOverTLS(t *testing.T) {
	port, certFile := testprogs.WebSocketEchoServerTLS(t)
	t.Setenv("SSL_CERT_FILE", certFile)
	src := generateFromSrc(t, testprogs.WebSocketTLSProgram(t, port))
	if got := runGeneratedC(t, src, "-lssl", "-lcrypto"); got != testprogs.WebSocketClientWant {
		t.Fatalf("получено:\n%s\nожидалось:\n%s", got, testprogs.WebSocketClientWant)
	}
}

// Ping (ответ pong), сообщение из двух фрагментов, закрытие (ответное
// закрытие) - кадры вручную, без готовой библиотеки.
func TestWebSocketPingFragmentsClose(t *testing.T) {
	port, done := testprogs.WebSocketRawServer(t)
	src := testprogs.WebSocketProgram(t, "фрагменты", port)
	got := runGeneratedC(t, generateFromSrc(t, src), "-lssl", "-lcrypto")
	if err := <-done; err != nil {
		t.Fatalf("сервер: %v", err)
	}
	if got != testprogs.WebSocketFragmentsWant {
		t.Fatalf("получено:\n%s\nожидалось:\n%s", got, testprogs.WebSocketFragmentsWant)
	}
}
