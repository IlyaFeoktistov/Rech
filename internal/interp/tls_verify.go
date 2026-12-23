package interp

import (
	"crypto/tls"
	"crypto/x509"
	"errors"

	"github.com/IlyaFeoktistov/Rech/internal/rtmsg"
)

// tlsDialMessage - текст ошибки клиентского рукопожатия: с причиной, если
// не прошла проверка сертификата (те же слова, что у cbackend,
// rech_tls_verify_message).
func tlsDialMessage(err error) string {
	var unknown x509.UnknownAuthorityError
	var invalid x509.CertificateInvalidError
	var host x509.HostnameError
	var verify *tls.CertificateVerificationError
	switch {
	case errors.As(err, &unknown):
		return rtmsg.TLSClientCertFailed(rtmsg.TLSCertUntrusted)
	case errors.As(err, &invalid) && invalid.Reason == x509.Expired:
		return rtmsg.TLSClientCertFailed(rtmsg.TLSCertExpired)
	case errors.As(err, &host):
		return rtmsg.TLSClientCertFailed(rtmsg.TLSCertWrongHost)
	case errors.As(err, &invalid), errors.As(err, &verify):
		return rtmsg.TLSClientCertFailed(rtmsg.TLSCertInvalid)
	}
	if isTimeout(err) {
		return rtmsg.HTTPTimedOut
	}
	return rtmsg.TLSClientHandshakeFailed
}
