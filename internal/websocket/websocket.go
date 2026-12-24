// Package websocket - протокол WebSocket (RFC 6455) для interp: рукопожатие
// (Sec-WebSocket-Accept) и кадры. cbackend реализует то же самое на C
// (internal/backend/cbackend/runtime/websocket) с теми же константами.
package websocket

import (
	"crypto/rand"
	"crypto/sha1" // #nosec G505 -- SHA-1 требует сам RFC 6455 для Sec-WebSocket-Accept, не для защиты.
	"encoding/base64"
	"encoding/binary"
	"errors"
	"io"
)

// GUID - строка из RFC 6455, 1.3: Sec-WebSocket-Accept = base64(SHA-1(ключ + GUID)).
const GUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

// Коды операций кадра (RFC 6455, 5.2).
const (
	OpContinuation byte = 0x0
	OpText         byte = 0x1
	OpBinary       byte = 0x2
	OpClose        byte = 0x8
	OpPing         byte = 0x9
	OpPong         byte = 0xA
)

// CloseNormal - код закрытия "нормальное завершение" (RFC 6455, 7.4.1).
const CloseNormal = 1000

var (
	// ErrClosed - собеседник прислал кадр закрытия.
	ErrClosed = errors.New("websocket: соединение закрыто")
	// ErrProtocol - кадр нарушает протокол.
	ErrProtocol = errors.New("websocket: нарушение протокола")
	// ErrTooLarge - сообщение длиннее предела.
	ErrTooLarge = errors.New("websocket: сообщение слишком большое")
)

// AcceptKey - значение Sec-WebSocket-Accept для ключа клиента key.
func AcceptKey(key string) string {
	sum := sha1.Sum([]byte(key + GUID)) // #nosec G401 -- см. импорт.
	return base64.StdEncoding.EncodeToString(sum[:])
}

// NewKey - случайный Sec-WebSocket-Key: 16 байт в base64.
func NewKey() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return base64.StdEncoding.EncodeToString(b[:])
}

// WriteFrame пишет один завершённый (FIN) кадр. mask - кадр клиента:
// полезная нагрузка маскируется случайным ключом (RFC 6455, 5.3).
func WriteFrame(w io.Writer, op byte, payload []byte, mask bool) error {
	head := make([]byte, 0, 14)
	head = append(head, 0x80|op)
	maskBit := byte(0)
	if mask {
		maskBit = 0x80
	}
	switch n := len(payload); {
	case n < 126:
		head = append(head, maskBit|byte(n))
	case n <= 0xFFFF:
		head = append(head, maskBit|126, byte(n>>8), byte(n))
	default:
		head = append(head, maskBit|127)
		head = binary.BigEndian.AppendUint64(head, uint64(n))
	}
	body := payload
	if mask {
		var key [4]byte
		_, _ = rand.Read(key[:])
		head = append(head, key[:]...)
		body = make([]byte, len(payload))
		for i, c := range payload {
			body[i] = c ^ key[i%4]
		}
	}
	if _, err := w.Write(append(head, body...)); err != nil {
		return err
	}
	return nil
}

// Conn - чтение сообщений с одной стороны соединения: w - куда отвечать
// на ping и close, client - своя сторона (маскирует ответы).
type Conn struct {
	R      io.Reader
	W      io.Writer
	Client bool
	// closeSent - кадр закрытия уже отправлен (Close или ответ на него).
	closeSent bool
}

// ReadMessage - следующее сообщение данных (OpText/OpBinary) целиком,
// склеенное из фрагментов. Ping отвечается pong, pong пропускается, кадр
// закрытия отвечается закрытием - ErrClosed.
func (c *Conn) ReadMessage(limit int) (byte, []byte, error) {
	var op byte
	var data []byte
	for {
		fin, frameOp, payload, err := c.readFrame(limit - len(data))
		if err != nil {
			return 0, nil, err
		}
		switch frameOp {
		case OpPing:
			if err := WriteFrame(c.W, OpPong, payload, c.Client); err != nil {
				return 0, nil, err
			}
			continue
		case OpPong:
			continue
		case OpClose:
			_ = c.sendClose(payload)
			return 0, nil, ErrClosed
		case OpText, OpBinary:
			if op != 0 {
				return 0, nil, ErrProtocol
			}
			op = frameOp
		case OpContinuation:
			if op == 0 {
				return 0, nil, ErrProtocol
			}
		default:
			return 0, nil, ErrProtocol
		}
		data = append(data, payload...)
		if fin {
			return op, data, nil
		}
	}
}

// Close отправляет кадр закрытия с кодом CloseNormal (один раз).
func (c *Conn) Close() error {
	var code [2]byte
	binary.BigEndian.PutUint16(code[:], CloseNormal)
	return c.sendClose(code[:])
}

func (c *Conn) sendClose(payload []byte) error {
	if c.closeSent {
		return nil
	}
	c.closeSent = true
	if len(payload) > 2 {
		payload = payload[:2]
	}
	return WriteFrame(c.W, OpClose, payload, c.Client)
}

// ReadFrame - один кадр как есть, без ответов на ping и закрытие (для
// тестов протокола); данные - не длиннее 1 ГиБ.
func (c *Conn) ReadFrame() (fin bool, op byte, payload []byte, err error) {
	return c.readFrame(1 << 30)
}

// readFrame читает один кадр; limit - сколько байт данных ещё можно
// принять в текущее сообщение.
func (c *Conn) readFrame(limit int) (fin bool, op byte, payload []byte, err error) {
	var head [2]byte
	if _, err := io.ReadFull(c.R, head[:]); err != nil {
		return false, 0, nil, err
	}
	fin, op = head[0]&0x80 != 0, head[0]&0x0F
	if head[0]&0x70 != 0 {
		return false, 0, nil, ErrProtocol
	}
	masked := head[1]&0x80 != 0
	n := uint64(head[1] & 0x7F)
	control := op&0x8 != 0
	if control && (n > 125 || !fin) {
		return false, 0, nil, ErrProtocol
	}
	switch n {
	case 126:
		var ext [2]byte
		if _, err := io.ReadFull(c.R, ext[:]); err != nil {
			return false, 0, nil, err
		}
		n = uint64(binary.BigEndian.Uint16(ext[:]))
	case 127:
		var ext [8]byte
		if _, err := io.ReadFull(c.R, ext[:]); err != nil {
			return false, 0, nil, err
		}
		n = binary.BigEndian.Uint64(ext[:])
	}
	if !control && n > uint64(max(limit, 0)) {
		return false, 0, nil, ErrTooLarge
	}
	var key [4]byte
	if masked {
		if _, err := io.ReadFull(c.R, key[:]); err != nil {
			return false, 0, nil, err
		}
	}
	payload = make([]byte, n)
	if _, err := io.ReadFull(c.R, payload); err != nil {
		return false, 0, nil, err
	}
	if masked {
		for i := range payload {
			payload[i] ^= key[i%4]
		}
	}
	return fin, op, payload, nil
}
