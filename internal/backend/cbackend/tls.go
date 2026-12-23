// TLS для "слушать_tcp_защищённо" (сервер) и "запрос" по адресу с
// "https://" (клиент, HTTP highload пункт 5) - биндинг к
// OpenSSL (libssl/libcrypto), НЕ собственная реализация: в отличие от
// SHA-256/HMAC (crypto.go - самостоятельный C, принцип "не тянуть внешнюю
// библиотеку туда, где хватает стандартного алгоритма") настоящий TLS
// 1.2/1.3 стек с нуля - риск для безопасности, не место для этого
// принципа.
//
// Дизайн: rech_socket_t НЕ меняет представление (остаётся тем же голым
// int/SOCKET, что и в builtins_shared.go) - TLS-состояние живёт в
// ОТДЕЛЬНОМ связном списке rech_tls_registry (fd -> SSL_CTX* у слушателя,
// fd -> SSL* у принятого соединения), под общей блокировкой
// (RECH_TLS_LOCK/RECH_TLS_UNLOCK). Так rech_accept/rech_send/rech_recv/
// rech_close_socket остаются теми же именами/сигнатурами, что и в
// socketHelpers (builtins_shared.go) - ЛЮБОЙ код, построенный поверх них
// (httpHelpers - HTTP-клиент, httpserver.go - "принять_http"/
// "отправить_http_ответ", udp.go) продолжает работать без единой правки:
// TLS прозрачен для всего вышестоящего кода. Плата - O(n) поиск по списку
// при каждом send/recv (n - число одновременных TLS-соединений), приемлемо
// для этого среза языка (не highload-прокси).
package cbackend

import (
	"fmt"

	"github.com/IlyaFeoktistov/Rech/internal/rtmsg"
)

// tlsRegistryCode - структура записи реестра и блокировка вокруг неё (см.
// package doc выше). listen_ctx != NULL - запись слушателя ("слушать_tcp_
// защищённо"), ssl != NULL - запись принятого TLS-соединения (rech_accept)
// - ровно одно из двух ненулевое в любой существующей записи. Блокировка -
// pthread_mutex_t/CRITICAL_SECTION (ir_generator.go подключает <pthread.h>
// на POSIX при ctx.usesTLS, как и при usesThreads/usesMutex) - своя,
// отдельная от "Блокировка" (mutex.go, Rech-facing тип): реестр мутируется
// изнутри rech_accept/rech_close_socket независимо от того, использует ли
// сама ПРОГРАММА потоки/"Блокировка" вообще.
const tlsRegistryCode = `typedef struct rech_tls_entry {
    rech_socket_t fd;
    SSL_CTX *listen_ctx;
    SSL *ssl;
    struct rech_tls_entry *next;
} rech_tls_entry_t;

static rech_tls_entry_t *rech_tls_registry = NULL;
#ifdef _WIN32
static CRITICAL_SECTION rech_tls_lock;
static volatile LONG rech_tls_lock_ready = 0;
static void rech_tls_lock_init(void) {
    if (InterlockedCompareExchange(&rech_tls_lock_ready, 1, 0) == 0) {
        InitializeCriticalSection(&rech_tls_lock);
    }
}
#define RECH_TLS_LOCK() (rech_tls_lock_init(), EnterCriticalSection(&rech_tls_lock))
#define RECH_TLS_UNLOCK() LeaveCriticalSection(&rech_tls_lock)
#else
static pthread_mutex_t rech_tls_lock = PTHREAD_MUTEX_INITIALIZER;
#define RECH_TLS_LOCK() pthread_mutex_lock(&rech_tls_lock)
#define RECH_TLS_UNLOCK() pthread_mutex_unlock(&rech_tls_lock)
#endif

// rech_tls_register - добавляет запись реестра (listen_ctx для слушателя,
// ssl для принятого соединения - вызывающий код передаёт ровно один из
// двух, второй NULL).
static void rech_tls_register(rech_socket_t fd, SSL_CTX *listen_ctx, SSL *ssl) {
    rech_tls_entry_t *e = malloc(sizeof(rech_tls_entry_t));
    e->fd = fd;
    e->listen_ctx = listen_ctx;
    e->ssl = ssl;
    RECH_TLS_LOCK();
    e->next = rech_tls_registry;
    rech_tls_registry = e;
    RECH_TLS_UNLOCK();
}

// rech_tls_listen_ctx - SSL_CTX слушателя fd, или NULL, если fd не
// зарегистрирован как защищённый слушатель ("сетевой_узел"/rech_listen_tcp
// без TLS) - решает, нужно ли rech_accept начинать TLS-рукопожатие.
static SSL_CTX *rech_tls_listen_ctx(rech_socket_t fd) {
    RECH_TLS_LOCK();
    SSL_CTX *found = NULL;
    for (rech_tls_entry_t *e = rech_tls_registry; e != NULL; e = e->next) {
        if (e->fd == fd && e->listen_ctx != NULL) {
            found = e->listen_ctx;
            break;
        }
    }
    RECH_TLS_UNLOCK();
    return found;
}

// rech_tls_conn - SSL принятого соединения fd, или NULL, если fd - обычный
// (не TLS) сокет - решает, идут ли rech_send/rech_recv через SSL_write/
// SSL_read или напрямую через send/recv.
static SSL *rech_tls_conn(rech_socket_t fd) {
    RECH_TLS_LOCK();
    SSL *found = NULL;
    for (rech_tls_entry_t *e = rech_tls_registry; e != NULL; e = e->next) {
        if (e->fd == fd && e->ssl != NULL) {
            found = e->ssl;
            break;
        }
    }
    RECH_TLS_UNLOCK();
    return found;
}

// rech_tls_unregister - снимает запись fd (соединения ИЛИ слушателя) из
// реестра и возвращает её вызывающему коду (rech_close_socket) для
// освобождения SSL/SSL_CTX - NULL, если fd в реестре не было (обычный
// сокет, закрывается как раньше).
static rech_tls_entry_t *rech_tls_unregister(rech_socket_t fd) {
    RECH_TLS_LOCK();
    rech_tls_entry_t **pp = &rech_tls_registry;
    rech_tls_entry_t *found = NULL;
    while (*pp != NULL) {
        if ((*pp)->fd == fd) {
            found = *pp;
            *pp = found->next;
            break;
        }
        pp = &(*pp)->next;
    }
    RECH_TLS_UNLOCK();
    return found;
}

`

// tlsSocketOpsCode - rech_accept/rech_send/rech_recv/rech_close_socket -
// ИМЕНА И СИГНАТУРЫ те же, что и у plainSocketOpsCode (builtins_shared.go),
// эмитируется вместо неё, когда ctx.usesTLS (см. package doc выше и
// ir_generator.go).
var tlsSocketOpsCode = fmt.Sprintf(`static %[6]s rech_accept(rech_socket_t s) {
    rech_socket_t c = accept(s, NULL, NULL);
    if (c == RECH_INVALID_SOCKET) {
#ifdef _WIN32
        if (WSAGetLastError() == WSAETIMEDOUT) {
            return %[6]s_empty();
        }
#else
        // EINTR - см. package doc rech_accept в builtins_shared.go
        // (plainSocketOpsCode) - тот же смысл здесь.
        if (errno == EAGAIN || errno == EWOULDBLOCK || errno == EINTR) {
            return %[6]s_empty();
        }
#endif
        rech_error_as(RECH_ERR_NETWORK, "%[1]s");
    }
    SSL_CTX *listen_ctx = rech_tls_listen_ctx(s);
    if (listen_ctx != NULL) {
        SSL *ssl = SSL_new(listen_ctx);
        SSL_set_fd(ssl, (int)c);
        if (SSL_accept(ssl) <= 0) {
            SSL_free(ssl);
#ifdef _WIN32
            closesocket(c);
#else
            close(c);
#endif
            rech_error_as(RECH_ERR_NETWORK, "%[2]s");
        }
        rech_tls_register(c, NULL, ssl);
    }
    return %[6]s_wrap(c);
}

// rech_send_raw - см. package doc её же в plainSocketOpsCode
// (builtins_shared.go) - та же явная длина вместо strlen(data), только
// SSL_write вместо send(), когда s зарегистрирован как TLS-соединение.
static void rech_send_raw(rech_socket_t s, const char *data, long long len) {
    SSL *ssl = rech_tls_conn(s);
    long long sent = 0;
    while (sent < len) {
        long long n = ssl != NULL
            ? SSL_write(ssl, data + sent, (int)(len - sent))
            : send(s, data + sent, (int)(len - sent), 0);
        if (n <= 0) {
            rech_error_as(RECH_ERR_NETWORK, "%[3]s");
        }
        sent += n;
    }
}

static void rech_send(rech_socket_t s, const char *data) {
    rech_send_raw(s, data, (long long)strlen(data));
}

// rech_socket_read_raw - см. package doc её же в plainSocketOpsCode
// (builtins_shared.go, вариант без TLS) - ТА ЖЕ роль здесь: единственная
// точка настоящего чтения, через которую идут rech_recv ниже,
// rech_recv_http_request (httpserver.go) и rech_recv_until_close
// (httpHelpers) - без этого TLS работал бы только для "получить" напрямую,
// но не для HTTP-сервера/клиента поверх него (найденный и исправленный
// баг - "принять_http" зависал, читая ещё зашифрованные байты raw recv()).
static long long rech_socket_read_raw(rech_socket_t s, char *buf, long long max) {
    SSL *ssl = rech_tls_conn(s);
    return ssl != NULL ? SSL_read(ssl, buf, (int)max) : recv(s, buf, (int)max, 0);
}

%[7]sstatic void rech_close_socket(rech_socket_t s) {
    rech_pend_drop((void *)(intptr_t)s);
    rech_tls_entry_t *entry = rech_tls_unregister(s);
    if (entry != NULL) {
        if (entry->ssl != NULL) {
            SSL_shutdown(entry->ssl);
            SSL_free(entry->ssl);
        }
        if (entry->listen_ctx != NULL) {
            SSL_CTX_free(entry->listen_ctx);
        }
        free(entry);
    }
#ifdef _WIN32
    closesocket(s);
#else
    close(s);
#endif
}

`, rtmsg.SocketAcceptFailed, rtmsg.TLSHandshakeFailed, rtmsg.SocketSendFailed, rtmsg.SocketRecvInvalidMax, rtmsg.SocketRecvFailed, mangleType("?Сокет"), recvTextCode)

// tlsListenSecureCode - "слушать_tcp_защищённо(порт, файл_сертификата,
// файл_ключа)": обычный rech_listen_tcp (bind+listen, socketTypeAndConnectCode
// - TLS тут ни при чём, это просто TCP) + SSL_CTX, настроенный на PEM-пару
// сертификат/ключ, зарегистрированный за fd слушателя - rech_accept выше
// сам находит его и делает TLS-рукопожатие на каждом принятом соединении.
// TLS_server_method()/неявная OPENSSL_init_ssl - OpenSSL >= 1.1.0 (более
// старые версии требовали SSLv23_server_method()+явный SSL_library_init() -
// не поддерживаются, современный минимум).
var tlsListenSecureCode = fmt.Sprintf(`static rech_socket_t rech_listen_tcp_secure(long long port, const char *certfile, const char *keyfile) {
#ifndef _WIN32
    // SIGPIPE - см. package doc socketTypeAndConnectCode (builtins_shared.go) -
    // тот же вызов ЕСТЬ и в rech_listen_tcp там (socketHelpersTLS несёт
    // весь socketTypeAndConnectCode безусловно), но КОД функции - не то же
    // самое, что её ВЫЗОВ: программа, слушающая ТОЛЬКО через "слушать_
    // tcp_защищённо", никогда не выполнит rech_listen_tcp вообще - вызов
    // здесь обязателен, не избыточен.
    signal(SIGPIPE, SIG_IGN);
#endif
    SSL_CTX *ctx = SSL_CTX_new(TLS_server_method());
    if (ctx == NULL) {
        rech_error_as(RECH_ERR_NETWORK, "%[1]s");
    }
    if (SSL_CTX_use_certificate_file(ctx, certfile, SSL_FILETYPE_PEM) <= 0 ||
        SSL_CTX_use_PrivateKey_file(ctx, keyfile, SSL_FILETYPE_PEM) <= 0) {
        SSL_CTX_free(ctx);
        rech_error_as(RECH_ERR_NETWORK, "%[1]s");
    }
    rech_socket_t s = rech_listen_tcp(port);
    rech_tls_register(s, ctx, NULL);
    return s;
}
`, rtmsg.TLSCertLoadFailed)

// tlsConnectCode - "запрос" по адресу с "https://": обычный
// rech_connect_tcp + клиентское TLS-рукопожатие поверх него, соединение
// регистрируется в том же реестре, что и серверные (rech_tls_register(s,
// NULL, ssl) - listen_ctx=NULL отличает клиентское соединение от
// слушателя), поэтому rech_send/rech_socket_read_raw/rech_close_socket
// находят его через rech_tls_conn без изменений. SSL_CTX - общий на
// программу (tlsTrustCode). SNI (SSL_set_tlsext_host_name) обязателен:
// серверы за виртуальным хостингом по имени (CDN) без него отвечают
// "handshake failure". SSL_VERIFY_PEER проверяет цепочку до доверенного
// корня, SSL_set1_host - совпадение имени хоста в сертификате (RFC 6125).
var tlsConnectCode = fmt.Sprintf(`static rech_socket_t rech_connect_tcp_tls(const char *host, long long port, long long timeout_ms) {
    rech_socket_t s = rech_connect_tcp_timeout(host, port, timeout_ms);
    SSL_CTX *ctx = rech_tls_client_ctx();
    if (ctx == NULL) {
        rech_error_as(RECH_ERR_NETWORK, "%[1]s");
    }
    SSL *ssl = SSL_new(ctx);
    if (ssl == NULL) {
        rech_error_as(RECH_ERR_NETWORK, "%[1]s");
    }
    SSL_set_tlsext_host_name(ssl, host);
    SSL_set1_host(ssl, host);
    SSL_set_fd(ssl, (int)s);
    rech_socket_clear_error();
    if (SSL_connect(ssl) <= 0) {
        long verify = SSL_get_verify_result(ssl);
        const char *msg = verify == X509_V_OK && rech_socket_timed_out() ? "%[2]s" : rech_tls_verify_message(verify);
        SSL_free(ssl);
#ifdef _WIN32
        closesocket(s);
#else
        close(s);
#endif
        rech_error_as(RECH_ERR_NETWORK, msg);
    }
    rech_tls_register(s, NULL, ssl);
    return s;
}
`, rtmsg.TLSClientHandshakeFailed, rtmsg.HTTPTimedOut)

// tlsTrustCode - общий на программу клиентский SSL_CTX, проверяющий
// сертификат сервера доверенными корнями машины, на которой программа
// запущена (не той, где собрана). SSL_CERT_FILE/SSL_CERT_DIR, если заданы, -
// проверка OpenSSL по ним (SSL_CTX_set_default_verify_paths). Иначе на
// Windows цепочку проверяет сама Windows (CertGetCertificateChain + политика
// SSL с именем хоста, как у Go и браузеров): локальное хранилище "ROOT"
// неполное, недостающие корни Windows докачивает только при такой проверке;
// результат переводится в коды X509_V_ERR_*, тексты ошибок те же
// (rech_tls_verify_message). На остальных системах - первый существующий
// пакет сертификатов из известных расположений дистрибутивов (тот же
// список, что у crypto/x509 Go). Создаётся при первом https-запросе под
// RECH_TLS_LOCK.
const tlsTrustCode = `#ifdef _WIN32
#include <wincrypt.h>
static long rech_tls_win_error(DWORD err) {
    switch (err) {
    case (DWORD)CERT_E_EXPIRED:
        return X509_V_ERR_CERT_HAS_EXPIRED;
    case (DWORD)CERT_E_CN_NO_MATCH:
        return X509_V_ERR_HOSTNAME_MISMATCH;
    case (DWORD)CERT_E_UNTRUSTEDROOT:
    case (DWORD)CERT_E_CHAINING:
    case (DWORD)TRUST_E_CERT_SIGNATURE:
        return X509_V_ERR_UNABLE_TO_GET_ISSUER_CERT_LOCALLY;
    default:
        return X509_V_ERR_CERT_REJECTED;
    }
}

static int rech_tls_win_add(HCERTSTORE store, X509 *x, PCCERT_CONTEXT *out) {
    unsigned char *der = NULL;
    int len = i2d_X509(x, &der);
    if (len <= 0) {
        return 0;
    }
    BOOL ok = CertAddEncodedCertificateToStore(store, X509_ASN_ENCODING, der, (DWORD)len, CERT_STORE_ADD_ALWAYS, out);
    OPENSSL_free(der);
    return ok ? 1 : 0;
}

static int rech_tls_win_verify(X509_STORE_CTX *xctx, void *arg) {
    (void)arg;
    X509 *leaf = X509_STORE_CTX_get0_cert(xctx);
    const char *host = X509_VERIFY_PARAM_get0_host(X509_STORE_CTX_get0_param(xctx), 0);
    HCERTSTORE mem = CertOpenStore(CERT_STORE_PROV_MEMORY, 0, 0, 0, NULL);
    PCCERT_CONTEXT leaf_ctx = NULL;
    long code = X509_V_ERR_CERT_REJECTED;
    if (mem != NULL && leaf != NULL && rech_tls_win_add(mem, leaf, &leaf_ctx)) {
        STACK_OF(X509) *untrusted = X509_STORE_CTX_get0_untrusted(xctx);
        for (int i = 0; untrusted != NULL && i < sk_X509_num(untrusted); i++) {
            rech_tls_win_add(mem, sk_X509_value(untrusted, i), NULL);
        }
        LPSTR usage[] = {szOID_PKIX_KP_SERVER_AUTH};
        CERT_CHAIN_PARA para;
        memset(&para, 0, sizeof(para));
        para.cbSize = sizeof(para);
        para.RequestedUsage.dwType = USAGE_MATCH_TYPE_AND;
        para.RequestedUsage.Usage.cUsageIdentifier = 1;
        para.RequestedUsage.Usage.rgpszUsageIdentifier = usage;
        PCCERT_CHAIN_CONTEXT chain = NULL;
        if (CertGetCertificateChain(NULL, leaf_ctx, NULL, mem, &para, 0, NULL, &chain)) {
            WCHAR whost[256] = {0};
            if (host != NULL) {
                MultiByteToWideChar(CP_UTF8, 0, host, -1, whost, 255);
            }
            SSL_EXTRA_CERT_CHAIN_POLICY_PARA extra;
            memset(&extra, 0, sizeof(extra));
            extra.cbSize = sizeof(extra);
            extra.dwAuthType = AUTHTYPE_SERVER;
            extra.pwszServerName = host != NULL ? whost : NULL;
            CERT_CHAIN_POLICY_PARA policy;
            memset(&policy, 0, sizeof(policy));
            policy.cbSize = sizeof(policy);
            policy.pvExtraPolicyPara = &extra;
            CERT_CHAIN_POLICY_STATUS status;
            memset(&status, 0, sizeof(status));
            status.cbSize = sizeof(status);
            if (CertVerifyCertificateChainPolicy(CERT_CHAIN_POLICY_SSL, chain, &policy, &status)) {
                code = status.dwError == 0 ? X509_V_OK : rech_tls_win_error(status.dwError);
            }
            CertFreeCertificateChain(chain);
        }
    }
    if (leaf_ctx != NULL) {
        CertFreeCertificateContext(leaf_ctx);
    }
    if (mem != NULL) {
        CertCloseStore(mem, 0);
    }
    X509_STORE_CTX_set_error(xctx, (int)code);
    return code == X509_V_OK;
}

static void rech_tls_add_system_roots(SSL_CTX *ctx) {
    if (getenv("SSL_CERT_FILE") != NULL || getenv("SSL_CERT_DIR") != NULL) {
        return;
    }
    SSL_CTX_set_cert_verify_callback(ctx, rech_tls_win_verify, NULL);
}
#else
static const char *const rech_tls_bundle_paths[] = {
    "/etc/ssl/certs/ca-certificates.crt",
    "/etc/pki/tls/certs/ca-bundle.crt",
    "/etc/ssl/ca-bundle.pem",
    "/etc/pki/tls/cacert.pem",
    "/etc/pki/ca-trust/extracted/pem/tls-ca-bundle.pem",
    "/etc/ssl/cert.pem",
    NULL,
};
static void rech_tls_add_system_roots(SSL_CTX *ctx) {
    if (getenv("SSL_CERT_FILE") != NULL) {
        return;
    }
    for (int i = 0; rech_tls_bundle_paths[i] != NULL; i++) {
        if (access(rech_tls_bundle_paths[i], R_OK) == 0 &&
            SSL_CTX_load_verify_locations(ctx, rech_tls_bundle_paths[i], NULL) == 1) {
            return;
        }
    }
}
#endif

static SSL_CTX *rech_tls_client_ctx_cached = NULL;
static SSL_CTX *rech_tls_client_ctx(void) {
    RECH_TLS_LOCK();
    if (rech_tls_client_ctx_cached == NULL) {
        SSL_CTX *ctx = SSL_CTX_new(TLS_client_method());
        if (ctx != NULL) {
            SSL_CTX_set_verify(ctx, SSL_VERIFY_PEER, NULL);
            SSL_CTX_set_default_verify_paths(ctx);
            rech_tls_add_system_roots(ctx);
            rech_tls_client_ctx_cached = ctx;
        }
    }
    SSL_CTX *ctx = rech_tls_client_ctx_cached;
    RECH_TLS_UNLOCK();
    return ctx;
}
`

// tlsVerifyMessageCode - текст ошибки рукопожатия по результату проверки
// сертификата (X509_V_OK - сбой не в сертификате).
var tlsVerifyMessageCode = fmt.Sprintf(`static const char *rech_tls_verify_message(long result) {
    switch (result) {
    case X509_V_OK:
        return "%[1]s";
    case X509_V_ERR_DEPTH_ZERO_SELF_SIGNED_CERT:
    case X509_V_ERR_SELF_SIGNED_CERT_IN_CHAIN:
    case X509_V_ERR_UNABLE_TO_GET_ISSUER_CERT:
    case X509_V_ERR_UNABLE_TO_GET_ISSUER_CERT_LOCALLY:
    case X509_V_ERR_UNABLE_TO_VERIFY_LEAF_SIGNATURE:
        return "%[2]s";
    case X509_V_ERR_CERT_HAS_EXPIRED:
    case X509_V_ERR_CERT_NOT_YET_VALID:
        return "%[3]s";
    case X509_V_ERR_HOSTNAME_MISMATCH:
        return "%[4]s";
    default:
        return "%[5]s";
    }
}
`, rtmsg.TLSClientHandshakeFailed,
	rtmsg.TLSClientCertFailed(rtmsg.TLSCertUntrusted),
	rtmsg.TLSClientCertFailed(rtmsg.TLSCertExpired),
	rtmsg.TLSClientCertFailed(rtmsg.TLSCertWrongHost),
	rtmsg.TLSClientCertFailed(rtmsg.TLSCertInvalid))

// socketHelpersTLS - вариант socketHelpers (builtins_shared.go) для
// программы, использующей "слушать_tcp_защищённо" ИЛИ "запрос" (HTTP-
// клиент теперь тоже TLS-осведомлён, см. package doc tlsConnectCode) - см.
// package doc выше.
var socketHelpersTLS = socketTypeAndConnectCode + tlsRegistryCode + tlsSocketOpsCode + tlsListenSecureCode + tlsTrustCode + tlsVerifyMessageCode + httpTimeoutCode + tlsConnectCode
