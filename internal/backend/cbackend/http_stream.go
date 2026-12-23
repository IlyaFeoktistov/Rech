package cbackend

import (
	"fmt"

	"github.com/IlyaFeoktistov/Rech/internal/ir"
	"github.com/IlyaFeoktistov/Rech/internal/rtmsg"
)

// httpStreamFuncName - "запрос_потоком(запрос, обработчик): Ответ".
const httpStreamFuncName = "запрос_потоком"

// httpStreamCallableSig - тип обработчика: Вызываемый(Строка): Ничто.
func httpStreamCallableSig() ir.Type {
	return ir.CallableType([]ir.Type{ir.TypeString}, nil)
}

// httpStreamCode - rech_http_request_stream: тот же запрос, что
// rech_http_request (rech_http_open), но тело ответа отдаётся обработчику
// порциями по мере прихода - уже без chunked-разметки и разрезанными по
// границам символов UTF-8 (порция - всегда целые символы). Ответ - код и
// заголовки, тело пустое. Исключение из обработчика (или сетевая ошибка
// посреди тела) закрывает соединение и уходит дальше тем же rech_throw.
func httpStreamCode(ctx *irGenCtx) string {
	return fmt.Sprintf(`typedef struct {
    char *buf;
    size_t len, cap;
} rech_stream_pend_t;

static void rech_stream_emit(%[1]s cb, rech_stream_pend_t *p, const char *data, size_t len, int final) {
    if (p->len + len + 1 > p->cap) {
        while (p->len + len + 1 > p->cap) {
            p->cap = p->cap ? p->cap * 2 : 4096;
        }
        p->buf = realloc(p->buf, p->cap);
    }
    memcpy(p->buf + p->len, data, len);
    p->len += len;
    size_t cut = final ? p->len : p->len - rech_utf8_incomplete_tail((const unsigned char *)p->buf, p->len);
    if (cut == 0) {
        return;
    }
    char *piece = malloc(cut + 1);
    memcpy(piece, p->buf, cut);
    memmove(p->buf, p->buf + cut, p->len - cut);
    p->len -= cut;
    cb.fn(cb.env, rech_text_take(piece, cut));
}

typedef struct {
    int state;
    long long left;
    char line[64];
    int line_len;
} rech_chunk_state_t;

/* Возвращает 1, когда встречен последний (нулевой) кусок. */
static int rech_chunk_feed(rech_chunk_state_t *st, %[1]s cb, rech_stream_pend_t *p, const char *data, size_t len) {
    size_t i = 0;
    while (i < len) {
        if (st->state == 0) {
            char c = data[i++];
            if (c == '\n') {
                st->line[st->line_len] = '\0';
                st->left = strtoll(st->line, NULL, 16);
                st->line_len = 0;
                if (st->left == 0) {
                    return 1;
                }
                st->state = 1;
            } else if (st->line_len < (int)sizeof(st->line) - 1) {
                st->line[st->line_len++] = c;
            }
        } else if (st->state == 1) {
            size_t take = len - i < (size_t)st->left ? len - i : (size_t)st->left;
            rech_stream_emit(cb, p, data + i, take, 0);
            i += take;
            st->left -= (long long)take;
            if (st->left == 0) {
                st->state = 2;
            }
        } else {
            if (data[i++] == '\n') {
                st->state = 0;
            }
        }
    }
    return 0;
}

static long long rech_http_content_length(const char *headers) {
    static const char want[] = "\ncontent-length:";
    for (const char *p = headers; *p; p++) {
        size_t k = 0;
        while (want[k] && p[k] && (p[k] | 0x20) == (want[k] | 0x20)) {
            k++;
        }
        if (want[k] == '\0') {
            return strtoll(p + k, NULL, 10);
        }
    }
    return -1;
}

static void rech_http_stream_fail(rech_socket_t s, char *buf, const char *msg) {
    free(buf);
    rech_close_socket(s);
    rech_error_as(RECH_ERR_NETWORK, msg);
}

static %[2]s rech_http_request_stream(%[3]s req, %[1]s cb) {
    rech_socket_t s = rech_http_open(req);
    size_t cap = 4096, len = 0;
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
        if (n < 0) {
            rech_http_stream_fail(s, buf, rech_socket_timed_out() ? "%[4]s" : "%[5]s");
        }
        if (n == 0) {
            rech_http_stream_fail(s, buf, "%[5]s");
        }
        len += (size_t)n;
    }

    %[2]s resp;
    memset(&resp, 0, sizeof(resp));
    const char *sp1 = strchr(buf, ' ');
    resp.%[6]s = sp1 ? strtoll(sp1 + 1, NULL, 10) : 0;
    size_t header_len = (size_t)(sep - buf);
    char *headers = malloc(header_len + 1);
    memcpy(headers, buf, header_len);
    resp.%[7]s = rech_text_take(headers, header_len);
    resp.%[8]s = rech_dup("");
    int chunked = rech_http_is_chunked(buf, sep);
    long long remaining = chunked ? -1 : rech_http_content_length(resp.%[7]s);

    rech_stream_pend_t pend = {0};
    rech_chunk_state_t chunk = {0};
    char *start = sep + 4;
    size_t have = len - (size_t)(start - buf);

    %[9]s frame = {0};
    frame.prev = %[10]s;
    %[10]s = &frame;
    if (setjmp(frame.buf) == 0) {
        int done = 0;
        for (;;) {
            if (have > 0) {
                if (chunked) {
                    done = rech_chunk_feed(&chunk, cb, &pend, start, have);
                } else {
                    size_t take = remaining >= 0 && (long long)have > remaining ? (size_t)remaining : have;
                    rech_stream_emit(cb, &pend, start, take, 0);
                    if (remaining >= 0) {
                        remaining -= (long long)take;
                        done = remaining == 0;
                    }
                }
            }
            if (done || remaining == 0) {
                break;
            }
            rech_socket_clear_error();
            long long n = rech_socket_read_raw(s, buf, (long long)(cap - 1));
            if (n < 0) {
                rech_error_as(RECH_ERR_NETWORK, rech_socket_timed_out() ? "%[4]s" : "%[5]s");
            }
            if (n == 0) {
                break;
            }
            start = buf;
            have = (size_t)n;
        }
        rech_stream_emit(cb, &pend, "", 0, 1);
        %[10]s = frame.prev;
    } else {
        %[10]s = frame.prev;
        void *exc = frame.exc;
        free(pend.buf);
        free(buf);
        rech_close_socket(s);
        %[11]s(exc, %[12]s);
    }
    free(pend.buf);
    free(buf);
    rech_close_socket(s);
    return resp;
}

`, mangleCallableType(httpStreamCallableSig().Entity), mangleType("Ответ"), mangleType("Запрос"),
		rtmsg.HTTPTimedOut, rtmsg.HTTPRecvFailed, mangleField("код"), mangleField("заголовки"), mangleField("тело"),
		catchFrameType, catchTopVar, throwFunc, thrownTypeNameExpr("exc"))
}
