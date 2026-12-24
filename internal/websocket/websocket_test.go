package websocket

import (
	"bytes"
	"errors"
	"testing"
)

// Пример из RFC 6455, 1.3.
func TestAcceptKeyRFCExample(t *testing.T) {
	if got := AcceptKey("dGhlIHNhbXBsZSBub25jZQ=="); got != "s3pPLMBiTxaQ9kYGzzhZRbK+xOo=" {
		t.Fatalf("получено %q", got)
	}
}

// Кадр клиента маскирован и читается обратно; длины 0, 125, 126, 65536.
func TestFrameRoundTrip(t *testing.T) {
	for _, n := range []int{0, 125, 126, 65536} {
		payload := bytes.Repeat([]byte{'x'}, n)
		var buf bytes.Buffer
		if err := WriteFrame(&buf, OpBinary, payload, true); err != nil {
			t.Fatal(err)
		}
		if buf.Bytes()[1]&0x80 == 0 {
			t.Fatalf("%d: кадр клиента не маскирован", n)
		}
		c := &Conn{R: &buf, W: &bytes.Buffer{}}
		op, data, err := c.ReadMessage(1 << 20)
		if err != nil || op != OpBinary || !bytes.Equal(data, payload) {
			t.Fatalf("%d: %v %x %d байт", n, err, op, len(data))
		}
	}
}

func TestReadMessageProtocolErrors(t *testing.T) {
	cases := map[string][]byte{
		"неизвестный код":              {0x83, 0x00},
		"продолжение без начала":       {0x80, 0x00},
		"фрагментированный ping":       {0x09, 0x00},
		"управляющий длиннее 125":      {0x89, 0x7E, 0x00, 0x7E},
		"зарезервированные биты":       {0xC1, 0x00},
		"новое сообщение до окончания": {0x01, 0x00, 0x81, 0x00},
	}
	for name, raw := range cases {
		c := &Conn{R: bytes.NewReader(raw), W: &bytes.Buffer{}}
		if _, _, err := c.ReadMessage(1 << 20); !errors.Is(err, ErrProtocol) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestReadMessageTooLarge(t *testing.T) {
	var buf bytes.Buffer
	_ = WriteFrame(&buf, OpText, make([]byte, 100), false)
	c := &Conn{R: &buf, W: &bytes.Buffer{}}
	if _, _, err := c.ReadMessage(99); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("получено %v", err)
	}
}

// Закрытие отвечается закрытием один раз; Close после этого не шлёт второе.
func TestCloseRepliedOnce(t *testing.T) {
	out := &bytes.Buffer{}
	c := &Conn{R: bytes.NewReader([]byte{0x88, 0x02, 0x03, 0xE8}), W: out}
	if _, _, err := c.ReadMessage(1 << 20); !errors.Is(err, ErrClosed) {
		t.Fatalf("получено %v", err)
	}
	_ = c.Close()
	if !bytes.Equal(out.Bytes(), []byte{0x88, 0x02, 0x03, 0xE8}) {
		t.Fatalf("отправлено % x", out.Bytes())
	}
}
