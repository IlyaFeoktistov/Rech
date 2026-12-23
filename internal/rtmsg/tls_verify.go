package rtmsg

// Причина неудачной проверки сертификата сервера у клиентского TLS
// ("запрос" по "https://"): добавляется к TLSClientHandshakeFailed через
// ": ". Одни и те же слова в обоих backend'ах - cbackend выбирает по
// SSL_get_verify_result, interp - по типу ошибки crypto/x509.
const (
	TLSCertUntrusted = "сертификат сервера выдан недоверенным центром сертификации"
	TLSCertExpired   = "сертификат сервера просрочен или ещё не действует"
	TLSCertWrongHost = "сертификат сервера выдан для другого имени"
	TLSCertInvalid   = "сертификат сервера не прошёл проверку"
)

// TLSClientCertFailed - полный текст ошибки клиентского рукопожатия,
// провалившегося на проверке сертификата.
func TLSClientCertFailed(reason string) string {
	return TLSClientHandshakeFailed + ": " + reason
}
