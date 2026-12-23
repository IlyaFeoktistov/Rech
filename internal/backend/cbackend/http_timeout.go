package cbackend

import (
	"fmt"

	"github.com/IlyaFeoktistov/Rech/internal/rtmsg"
)

// httpTimeoutCode - "Запрос.таймаут_мс" у "запрос": предел ожидания
// каждого шага (подключение - неблокирующий connect + poll/WSAPoll;
// отправка и каждая порция ответа - SO_SNDTIMEO/SO_RCVTIMEO). ms <= 0 -
// без предела. rech_socket_timed_out - последняя ошибка сокета - истёкшее
// ожидание (errno/WSAGetLastError обнуляются перед операцией вызывающим
// кодом, чтобы не принять за таймаут старое значение).
var httpTimeoutCode = fmt.Sprintf(`#ifndef _WIN32
#include <poll.h>
#endif
static void rech_socket_set_timeout(rech_socket_t s, long long ms) {
    if (ms <= 0) {
        return;
    }
#ifdef _WIN32
    DWORD t = (DWORD)ms;
#else
    struct timeval t;
    t.tv_sec = (time_t)(ms / 1000);
    t.tv_usec = (suseconds_t)((ms %% 1000) * 1000);
#endif
    setsockopt(s, SOL_SOCKET, SO_RCVTIMEO, (const char *)&t, sizeof(t));
    setsockopt(s, SOL_SOCKET, SO_SNDTIMEO, (const char *)&t, sizeof(t));
}

static void rech_socket_clear_error(void) {
#ifdef _WIN32
    WSASetLastError(0);
#else
    errno = 0;
#endif
}

static int rech_socket_timed_out(void) {
#ifdef _WIN32
    int e = WSAGetLastError();
    return e == WSAETIMEDOUT || e == WSAEWOULDBLOCK;
#else
    return errno == EAGAIN || errno == EWOULDBLOCK || errno == ETIMEDOUT;
#endif
}

static void rech_socket_set_blocking(rech_socket_t s, int blocking) {
#ifdef _WIN32
    u_long nb = blocking ? 0 : 1;
    ioctlsocket(s, FIONBIO, &nb);
#else
    int flags = fcntl(s, F_GETFL, 0);
    fcntl(s, F_SETFL, blocking ? (flags & ~O_NONBLOCK) : (flags | O_NONBLOCK));
#endif
}

static void rech_socket_abort(rech_socket_t s, const char *msg) {
#ifdef _WIN32
    closesocket(s);
#else
    close(s);
#endif
    rech_error_as(RECH_ERR_NETWORK, msg);
}

static rech_socket_t rech_connect_tcp_timeout(const char *host, long long port, long long ms) {
    if (ms <= 0) {
        return rech_connect_tcp(host, port);
    }
    rech_net_init();
#ifndef _WIN32
    signal(SIGPIPE, SIG_IGN);
#endif
    struct addrinfo hints, *res;
    memset(&hints, 0, sizeof(hints));
    hints.ai_family = AF_INET;
    hints.ai_socktype = SOCK_STREAM;
    char portbuf[16];
    snprintf(portbuf, sizeof(portbuf), "%%lld", port);
    if (getaddrinfo(host, portbuf, &hints, &res) != 0) {
        rech_error_as(RECH_ERR_NETWORK, "%[1]s");
    }
    rech_socket_t s = socket(res->ai_family, res->ai_socktype, res->ai_protocol);
    if (s == RECH_INVALID_SOCKET) {
        freeaddrinfo(res);
        rech_error_as(RECH_ERR_NETWORK, "%[2]s");
    }
    rech_socket_set_blocking(s, 0);
    int rc = connect(s, res->ai_addr, (int)res->ai_addrlen);
    freeaddrinfo(res);
    if (rc != 0) {
#ifdef _WIN32
        if (WSAGetLastError() != WSAEWOULDBLOCK) {
            rech_socket_abort(s, "%[3]s");
        }
        WSAPOLLFD p;
        p.fd = s;
        p.events = POLLOUT;
        p.revents = 0;
        int n = WSAPoll(&p, 1, (INT)ms);
#else
        if (errno != EINPROGRESS) {
            rech_socket_abort(s, "%[3]s");
        }
        struct pollfd p;
        p.fd = s;
        p.events = POLLOUT;
        p.revents = 0;
        int n = poll(&p, 1, (int)ms);
#endif
        if (n == 0) {
            rech_socket_abort(s, "%[4]s");
        }
        int err = 0;
        socklen_t len = sizeof(err);
        if (n < 0 || getsockopt(s, SOL_SOCKET, SO_ERROR, (char *)&err, &len) != 0 || err != 0) {
            rech_socket_abort(s, "%[3]s");
        }
    }
    rech_socket_set_blocking(s, 1);
    rech_socket_set_timeout(s, ms);
    return s;
}

`, rtmsg.SocketResolveFailed, rtmsg.SocketConnectCreate, rtmsg.SocketConnectFailed, rtmsg.HTTPTimedOut)
