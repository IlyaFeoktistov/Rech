// Package websocket - C-рантайм WebSocket (RFC 6455) для cbackend: клиент
// ("открыть_websocket"), сервер ("принять_websocket"), кадры. Тот же
// протокол, что у interp (internal/websocket), те же константы.
//
// Соединение - обычный rech_socket_t (TLS - через тот же реестр, что у
// HTTPS-клиента), байты, пришедшие вместе с ответом рукопожатия, хранятся
// в остатке сокета (rech_ws_rest) и читаются раньше новых. Требует: сокеты
// с TLS (rech_send_raw/rech_socket_read_raw/rech_connect_tcp_tls/
// rech_connect_tcp_timeout, RECH_TLS_LOCK), rech_header_value,
// rech_bytes_wrap, rech_text_take, исключения (кадр перехвата - для тихой
// отправки кадра закрытия).
package websocket

import (
	"fmt"
	"strings"

	"github.com/IlyaFeoktistov/Rech/internal/rtmsg"
	gows "github.com/IlyaFeoktistov/Rech/internal/websocket"
)

// Names - C-имена, вычисленные cbackend (манглинг - его внутренняя
// инфраструктура).
type Names struct {
	WS, Sock, Client                        string // "ВебСокет" и его поля
	Req, Addr, Port, Path, Headers, Timeout string // "Запрос" и его поля
	OptStr, ByteList, OptBytes              string // "?Строка", "Список<Байт>", "?Список<Байт>"
	CatchFrame, CatchTop                    string // кадр перехвата исключений
}

// esc - текст для C-строкового литерала.
func esc(s string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s)
}

// Code - C-рантайм WebSocket.
func Code(n Names) string {
	r := strings.NewReplacer(
		"$WS", n.WS, "$SOCK", n.Sock, "$CLIENT", n.Client,
		"$REQ", n.Req, "$ADDR", n.Addr, "$PORT", n.Port, "$PATH", n.Path, "$HEADERS", n.Headers, "$TIMEOUT", n.Timeout,
		"$OPTSTR", n.OptStr, "$BYTELIST", n.ByteList, "$OPTBYTES", n.OptBytes,
		"$FRAME", n.CatchFrame, "$TOP", n.CatchTop,
		"$GUID", gows.GUID, "$MAXMSG", fmt.Sprint(rtmsg.WSMaxMessageBytes),
		"$E_HANDSHAKE_TIMEOUT", esc(rtmsg.WSHandshakeTimedOut), "$E_HANDSHAKE", esc(rtmsg.WSHandshakeFailed),
		"$E_NOT_UPGRADE", esc(rtmsg.WSNotUpgrade), "$E_TIMEOUT", esc(rtmsg.WSTimedOut), "$E_RECV", esc(rtmsg.WSRecvFailed),
		"$E_PROTOCOL", esc(rtmsg.WSProtocolError), "$E_TOO_LARGE", esc(rtmsg.WSMessageTooLarge),
	)
	return r.Replace(code)
}

const code = `#include <openssl/sha.h>
#include <openssl/rand.h>
#include <openssl/evp.h>

/* rech_ws_accept_key - Sec-WebSocket-Accept для ключа key (28 символов + NUL). */
static void rech_ws_accept_key(const char *key, char out[32]) {
    static const char guid[] = "$GUID";
    size_t kl = strlen(key);
    unsigned char *buf = malloc(kl + sizeof(guid));
    memcpy(buf, key, kl);
    memcpy(buf + kl, guid, sizeof(guid) - 1);
    unsigned char sum[SHA_DIGEST_LENGTH];
    SHA1(buf, kl + sizeof(guid) - 1, sum);
    free(buf);
    EVP_EncodeBlock((unsigned char *)out, sum, SHA_DIGEST_LENGTH);
}

/* rech_ws_rest - байты, пришедшие вместе с ответом рукопожатия: читаются
   раньше новых. Список по сокету под тем же замком, что реестр TLS. */
typedef struct rech_ws_rest {
    rech_socket_t s;
    unsigned char *buf;
    size_t len, pos;
    struct rech_ws_rest *next;
} rech_ws_rest_t;
static rech_ws_rest_t *rech_ws_rests = NULL;

static void rech_ws_rest_put(rech_socket_t s, const unsigned char *b, size_t n) {
    rech_ws_rest_t *e = malloc(sizeof(rech_ws_rest_t));
    e->s = s;
    e->buf = malloc(n);
    memcpy(e->buf, b, n);
    e->len = n;
    e->pos = 0;
    RECH_TLS_LOCK();
    e->next = rech_ws_rests;
    rech_ws_rests = e;
    RECH_TLS_UNLOCK();
}

/* rech_ws_rest_take - до n байт остатка s в buf; число взятых. */
static size_t rech_ws_rest_take(rech_socket_t s, unsigned char *buf, size_t n) {
    if (rech_ws_rests == NULL) {
        return 0;
    }
    size_t got = 0;
    RECH_TLS_LOCK();
    for (rech_ws_rest_t **pp = &rech_ws_rests; *pp != NULL; pp = &(*pp)->next) {
        rech_ws_rest_t *e = *pp;
        if (e->s != s) {
            continue;
        }
        got = e->len - e->pos < n ? e->len - e->pos : n;
        memcpy(buf, e->buf + e->pos, got);
        e->pos += got;
        if (e->pos == e->len) {
            *pp = e->next;
            free(e->buf);
            free(e);
        }
        break;
    }
    RECH_TLS_UNLOCK();
    return got;
}

static void rech_ws_rest_drop(rech_socket_t s) {
    unsigned char sink[256];
    while (rech_ws_rest_take(s, sink, sizeof(sink)) > 0) {
    }
}

/* rech_ws_read_exact - ровно n байт: сначала остаток рукопожатия.
   1 - прочитано, 0 - конец потока до первого байта, -1 - ошибка или обрыв. */
static int rech_ws_read_exact(rech_socket_t s, unsigned char *buf, size_t n) {
    size_t got = rech_ws_rest_take(s, buf, n);
    while (got < n) {
        rech_socket_clear_error();
        long long k = rech_socket_read_raw(s, (char *)buf + got, (long long)(n - got));
        if (k <= 0) {
            return k == 0 && got == 0 ? 0 : -1;
        }
        got += (size_t)k;
    }
    return 1;
}

/* rech_ws_send_frame - один завершённый кадр; mask - кадр клиента. */
static void rech_ws_send_frame(rech_socket_t s, int op, const unsigned char *data, size_t len, int mask) {
    unsigned char *frame = malloc(14 + len);
    size_t h = 0;
    unsigned char mb = mask ? 0x80 : 0;
    frame[h++] = (unsigned char)(0x80 | op);
    if (len < 126) {
        frame[h++] = (unsigned char)(mb | len);
    } else if (len <= 0xFFFF) {
        frame[h++] = (unsigned char)(mb | 126);
        frame[h++] = (unsigned char)(len >> 8);
        frame[h++] = (unsigned char)len;
    } else {
        frame[h++] = (unsigned char)(mb | 127);
        for (int i = 7; i >= 0; i--) {
            frame[h++] = (unsigned char)((unsigned long long)len >> (8 * i));
        }
    }
    if (mask) {
        unsigned char k[4];
        RAND_bytes(k, 4);
        memcpy(frame + h, k, 4);
        h += 4;
        for (size_t i = 0; i < len; i++) {
            frame[h + i] = data[i] ^ k[i % 4];
        }
    } else if (len > 0) {
        memcpy(frame + h, data, len);
    }
    rech_send_raw(s, (const char *)frame, (long long)(h + len));
    free(frame);
}

/* rech_ws_closed - сокеты, по которым кадр закрытия уже отправлен: второй
   не шлётся (RFC 6455, 5.5.1). */
typedef struct rech_ws_closed {
    rech_socket_t s;
    struct rech_ws_closed *next;
} rech_ws_closed_t;
static rech_ws_closed_t *rech_ws_closed_list = NULL;

/* rech_ws_mark_closed - 1, если отмечен сейчас, 0 - уже был; forget -
   снять отметку (сокет закрывается, номер может достаться другому). */
static int rech_ws_mark_closed(rech_socket_t s, int forget) {
    int fresh = 1;
    RECH_TLS_LOCK();
    for (rech_ws_closed_t **pp = &rech_ws_closed_list; *pp != NULL; pp = &(*pp)->next) {
        if ((*pp)->s == s) {
            fresh = 0;
            if (forget) {
                rech_ws_closed_t *e = *pp;
                *pp = e->next;
                free(e);
            }
            break;
        }
    }
    if (fresh && !forget) {
        rech_ws_closed_t *e = malloc(sizeof(rech_ws_closed_t));
        e->s = s;
        e->next = rech_ws_closed_list;
        rech_ws_closed_list = e;
    }
    RECH_TLS_UNLOCK();
    return fresh;
}

/* rech_ws_send_close - кадр закрытия (один раз на соединение) без
   исключения: собеседник мог уже разорвать соединение. */
static void rech_ws_send_close(rech_socket_t s, int mask) {
    static const unsigned char normal[2] = {0x03, 0xE8};
    if (!rech_ws_mark_closed(s, 0)) {
        return;
    }
    $FRAME frame = {0};
    frame.prev = $TOP;
    $TOP = &frame;
    if (setjmp(frame.buf) == 0) {
        rech_ws_send_frame(s, 0x8, normal, 2, mask);
    }
    $TOP = frame.prev;
}

/* rech_ws_ieq - равенство ASCII-строк без учёта регистра. */
static int rech_ws_ieq(const char *a, const char *b) {
    for (; *a && *b; a++, b++) {
        char x = *a, y = *b;
        if (x >= 'A' && x <= 'Z') x = (char)(x + 32);
        if (y >= 'A' && y <= 'Z') y = (char)(y + 32);
        if (x != y) {
            return 0;
        }
    }
    return *a == *b;
}

static $WS rech_ws_make(rech_socket_t s, bool client) {
    $WS ws;
    ws.$SOCK = s;
    ws.$CLIENT = client;
    return ws;
}

static void rech_ws_clear_timeouts(rech_socket_t s) {
#ifdef _WIN32
    DWORD t = 0;
#else
    struct timeval t = {0, 0};
#endif
    setsockopt(s, SOL_SOCKET, SO_RCVTIMEO, (const char *)&t, sizeof(t));
    setsockopt(s, SOL_SOCKET, SO_SNDTIMEO, (const char *)&t, sizeof(t));
}

static void rech_ws_handshake_fail(rech_socket_t s, char *buf, const char *msg) {
    free(buf);
    rech_close_socket(s);
    rech_error_as(RECH_ERR_NETWORK, msg);
}

/* rech_ws_open - "открыть_websocket(запрос)". */
static $WS rech_ws_open($REQ req) {
    const char *host = req.$ADDR;
    int secure = 0;
    static const char *const secure_schemes[] = {"wss://", "https://"};
    static const char *const plain_schemes[] = {"ws://", "http://"};
    for (int i = 0; i < 2; i++) {
        size_t l = strlen(secure_schemes[i]);
        if (strncmp(host, secure_schemes[i], l) == 0) {
            host += l;
            secure = 1;
        }
    }
    for (int i = 0; i < 2; i++) {
        size_t l = strlen(plain_schemes[i]);
        if (strncmp(host, plain_schemes[i], l) == 0) {
            host += l;
        }
    }
    long long port = req.$PORT;
    rech_socket_t s = secure ? rech_connect_tcp_tls(host, port, req.$TIMEOUT) : rech_connect_tcp_timeout(host, port, req.$TIMEOUT);
    rech_socket_set_timeout(s, req.$TIMEOUT);

    unsigned char rnd[16];
    RAND_bytes(rnd, 16);
    char key[32];
    EVP_EncodeBlock((unsigned char *)key, rnd, 16);
    char host_hdr[300];
    if ((secure && port == 443) || (!secure && port == 80)) {
        snprintf(host_hdr, sizeof(host_hdr), "%s", host);
    } else {
        snprintf(host_hdr, sizeof(host_hdr), "%s:%lld", host, port);
    }
    const char *hdr_sep = req.$HEADERS[0] ? "\r\n" : "";
    const char *fmt = "GET %s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n%s%s\r\n";
    int need = snprintf(NULL, 0, fmt, req.$PATH, host_hdr, key, req.$HEADERS, hdr_sep);
    char *head = malloc((size_t)need + 1);
    snprintf(head, (size_t)need + 1, fmt, req.$PATH, host_hdr, key, req.$HEADERS, hdr_sep);
    rech_send_raw(s, head, need);
    free(head);

    size_t cap = 1024, len = 0;
    char *buf = malloc(cap);
    char *sep = NULL;
    for (;;) {
        buf[len] = '\0';
        if ((sep = strstr(buf, "\r\n\r\n")) != NULL) {
            break;
        }
        if (len + 1 >= cap) {
            cap *= 2;
            buf = realloc(buf, cap);
        }
        rech_socket_clear_error();
        long long n = rech_socket_read_raw(s, buf + len, (long long)(cap - len - 1));
        if (n <= 0) {
            rech_ws_handshake_fail(s, buf, n < 0 && rech_socket_timed_out() ? "$E_HANDSHAKE_TIMEOUT" : "$E_HANDSHAKE");
        }
        len += (size_t)n;
    }
    size_t head_len = (size_t)(sep - buf) + 4;
    if (len > head_len) {
        rech_ws_rest_put(s, (const unsigned char *)buf + head_len, len - head_len);
    }
    *sep = '\0';
    const char *sp = strchr(buf, ' ');
    char expected[32];
    rech_ws_accept_key(key, expected);
    $OPTSTR accept = rech_header_value(buf, "Sec-WebSocket-Accept");
    if (sp == NULL || strtoll(sp + 1, NULL, 10) != 101 || !accept.has || strcmp(accept.value, expected) != 0) {
        rech_ws_handshake_fail(s, buf, "$E_HANDSHAKE");
    }
    free(buf);
    rech_ws_clear_timeouts(s);
    return rech_ws_make(s, true);
}

/* rech_ws_accept - "принять_websocket(сокет, запрос)". */
static $WS rech_ws_accept(rech_socket_t s, $REQ req) {
    $OPTSTR upgrade = rech_header_value(req.$HEADERS, "Upgrade");
    $OPTSTR key = rech_header_value(req.$HEADERS, "Sec-WebSocket-Key");
    if (!upgrade.has || !rech_ws_ieq(upgrade.value, "websocket") || !key.has || key.value[0] == '\0') {
        rech_error_as(RECH_ERR_NETWORK, "$E_NOT_UPGRADE");
    }
    char accept[32];
    rech_ws_accept_key(key.value, accept);
    char resp[160];
    int n = snprintf(resp, sizeof(resp), "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n", accept);
    rech_send_raw(s, resp, n);
    return rech_ws_make(s, false);
}

static void rech_ws_send_text($WS ws, const char *text) {
    rech_ws_send_frame(ws.$SOCK, 0x1, (const unsigned char *)text, strlen(text), ws.$CLIENT);
}

static void rech_ws_send_bytes($WS ws, $BYTELIST *b) {
    rech_ws_send_frame(ws.$SOCK, 0x2, (const unsigned char *)b->data, (size_t)b->len, ws.$CLIENT);
}

static void rech_ws_recv_fail(unsigned char *data, unsigned char *payload, const char *msg) {
    free(data);
    free(payload);
    rech_error_as(RECH_ERR_NETWORK, msg);
}

static const char *rech_ws_read_error(void) {
    return rech_socket_timed_out() ? "$E_TIMEOUT" : "$E_RECV";
}

/* rech_ws_recv - следующее сообщение данных целиком (из фрагментов): 1 -
   в *out/*out_len, 0 - соединение закрыто. Ping - ответ pong, pong -
   пропуск, закрытие - ответное закрытие и 0. */
static int rech_ws_recv($WS ws, unsigned char **out, size_t *out_len) {
    rech_socket_t s = ws.$SOCK;
    unsigned char *data = NULL;
    size_t len = 0;
    int op = 0;
    for (;;) {
        unsigned char h[2];
        rech_socket_clear_error();
        int r = rech_ws_read_exact(s, h, 2);
        if (r == 0) {
            free(data);
            return 0;
        }
        if (r < 0) {
            rech_ws_recv_fail(data, NULL, rech_ws_read_error());
        }
        int fin = (h[0] & 0x80) != 0, fop = h[0] & 0x0F;
        int masked = (h[1] & 0x80) != 0, control = (fop & 0x8) != 0;
        unsigned long long n = h[1] & 0x7F;
        if ((h[0] & 0x70) != 0 || (control && (n > 125 || !fin))) {
            rech_ws_recv_fail(data, NULL, "$E_PROTOCOL");
        }
        if (n >= 126) {
            unsigned char ext[8];
            size_t k = n == 126 ? 2 : 8;
            if (rech_ws_read_exact(s, ext, k) != 1) {
                rech_ws_recv_fail(data, NULL, rech_ws_read_error());
            }
            n = 0;
            for (size_t i = 0; i < k; i++) {
                n = (n << 8) | ext[i];
            }
        }
        if (!control && n > (unsigned long long)$MAXMSG - len) {
            rech_ws_recv_fail(data, NULL, "$E_TOO_LARGE");
        }
        unsigned char mask[4] = {0, 0, 0, 0};
        if (masked && rech_ws_read_exact(s, mask, 4) != 1) {
            rech_ws_recv_fail(data, NULL, rech_ws_read_error());
        }
        unsigned char *payload = malloc((size_t)n + 1);
        if (n > 0 && rech_ws_read_exact(s, payload, (size_t)n) != 1) {
            rech_ws_recv_fail(data, payload, rech_ws_read_error());
        }
        if (masked) {
            for (size_t i = 0; i < (size_t)n; i++) {
                payload[i] ^= mask[i % 4];
            }
        }
        if (fop == 0x9) {
            rech_ws_send_frame(s, 0xA, payload, (size_t)n, ws.$CLIENT);
            free(payload);
            continue;
        }
        if (fop == 0xA) {
            free(payload);
            continue;
        }
        if (fop == 0x8) {
            free(payload);
            free(data);
            rech_ws_send_close(s, ws.$CLIENT);
            return 0;
        }
        if (fop == 0x1 || fop == 0x2) {
            if (op != 0) {
                rech_ws_recv_fail(data, payload, "$E_PROTOCOL");
            }
            op = fop;
        } else if (fop != 0x0 || op == 0) {
            rech_ws_recv_fail(data, payload, "$E_PROTOCOL");
        }
        data = realloc(data, len + (size_t)n + 1);
        memcpy(data + len, payload, (size_t)n);
        len += (size_t)n;
        free(payload);
        if (fin) {
            *out = data;
            *out_len = len;
            return 1;
        }
    }
}

static $OPTSTR rech_ws_recv_text($WS ws) {
    unsigned char *data;
    size_t len;
    if (!rech_ws_recv(ws, &data, &len)) {
        return $OPTSTR_empty();
    }
    return $OPTSTR_wrap(rech_text_take((char *)data, len));
}

static $OPTBYTES rech_ws_recv_bytes($WS ws) {
    unsigned char *data;
    size_t len;
    if (!rech_ws_recv(ws, &data, &len)) {
        return $OPTBYTES_empty();
    }
    $BYTELIST *b = rech_bytes_wrap(data, (long long)len);
    free(data);
    return $OPTBYTES_wrap(b);
}

static void rech_ws_close($WS ws) {
    rech_ws_send_close(ws.$SOCK, ws.$CLIENT);
    rech_ws_mark_closed(ws.$SOCK, 1);
    rech_ws_rest_drop(ws.$SOCK);
    rech_close_socket(ws.$SOCK);
}

`
