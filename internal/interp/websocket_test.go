package interp

import (
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/IlyaFeoktistov/Rech/internal/testprogs"
)

// Rech-клиент против сервера golang.org/x/net/websocket.
func TestWebSocketClientAgainstIndependentServer(t *testing.T) {
	port := testprogs.WebSocketEchoServer(t)
	if got := strings.TrimSpace(runSrc(t, testprogs.WebSocketProgram(t, "клиент", port))); got != testprogs.WebSocketClientWant {
		t.Fatalf("получено:\n%s\nожидалось:\n%s", got, testprogs.WebSocketClientWant)
	}
}

// Rech-сервер против клиента golang.org/x/net/websocket.
func TestWebSocketServerAgainstIndependentClient(t *testing.T) {
	port := testprogs.FreePort(t)
	client := testprogs.StartWebSocketClient(port)
	got := strings.TrimSpace(runSrc(t, testprogs.WebSocketProgram(t, "сервер", port)))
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

// Обычный ответ после пойманной ОшибкаСети из "принять_websocket" и
// следующий ответ на новом соединении - ровно Content-Length байт тела.
func TestWebSocketNotUpgradeThenPlainResponses(t *testing.T) {
	port := testprogs.FreePort(t)
	client := testprogs.StartPlainHTTPClient(port, len(testprogs.WebSocketNotUpgradeResponses))
	got := strings.TrimSpace(runSrc(t, testprogs.WebSocketProgram(t, "не_апгрейд", port)))
	res := <-client
	if res.Err != nil {
		t.Fatalf("клиент: %v", res.Err)
	}
	if !slices.Equal(res.Replies, testprogs.WebSocketNotUpgradeResponses) {
		t.Fatalf("ответы сервера: %q, ожидалось %q", res.Replies, testprogs.WebSocketNotUpgradeResponses)
	}
	if got != testprogs.WebSocketNotUpgradeWant {
		t.Fatalf("вывод сервера: %q", got)
	}
}

// wss:// - тот же клиент по TLS. Отдельным процессом: корни сертификатов Go
// читает один раз на процесс, SSL_CERT_FILE должен быть задан до этого.
func TestWebSocketClientOverTLS(t *testing.T) {
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		t.Skip("SSL_CERT_FILE Go учитывает только на Linux/BSD - на macOS и Windows сертификаты проверяет система")
	}
	if os.Getenv("RECH_WSS_CHILD") != "" {
		port, _ := strconv.Atoi(os.Getenv("RECH_WSS_PORT"))
		if got := strings.TrimSpace(runSrc(t, testprogs.WebSocketTLSProgram(t, port))); got != testprogs.WebSocketClientWant {
			t.Fatalf("получено:\n%s\nожидалось:\n%s", got, testprogs.WebSocketClientWant)
		}
		return
	}
	port, certFile := testprogs.WebSocketEchoServerTLS(t)
	// #nosec G204 -- запускается этот же тестовый бинарник.
	cmd := exec.Command(os.Args[0], "-test.run", "^TestWebSocketClientOverTLS$", "-test.v")
	cmd.Env = append(os.Environ(), "RECH_WSS_CHILD=1", "RECH_WSS_PORT="+strconv.Itoa(port), "SSL_CERT_FILE="+certFile)
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "--- PASS: TestWebSocketClientOverTLS") {
		t.Fatalf("%v\n%s", err, out)
	}
}

// Ping (ответ pong), сообщение из двух фрагментов, закрытие (ответное
// закрытие) - кадры вручную, без готовой библиотеки.
func TestWebSocketPingFragmentsClose(t *testing.T) {
	port, done := testprogs.WebSocketRawServer(t)
	src := testprogs.WebSocketProgram(t, "фрагменты", port)
	got := strings.TrimSpace(runSrc(t, src))
	if err := <-done; err != nil {
		t.Fatalf("сервер: %v", err)
	}
	if got != testprogs.WebSocketFragmentsWant {
		t.Fatalf("получено:\n%s\nожидалось:\n%s", got, testprogs.WebSocketFragmentsWant)
	}
}
