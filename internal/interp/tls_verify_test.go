package interp

import (
	"crypto/x509"
	"errors"
	"fmt"
	"testing"

	"github.com/IlyaFeoktistov/Rech/internal/rtmsg"
)

func TestTLSDialMessageNamesCertificateReason(t *testing.T) {
	cases := []struct {
		err  error
		want string
	}{
		{fmt.Errorf("обёртка: %w", x509.UnknownAuthorityError{}), rtmsg.TLSClientCertFailed(rtmsg.TLSCertUntrusted)},
		{x509.CertificateInvalidError{Reason: x509.Expired}, rtmsg.TLSClientCertFailed(rtmsg.TLSCertExpired)},
		{x509.HostnameError{Host: "a"}, rtmsg.TLSClientCertFailed(rtmsg.TLSCertWrongHost)},
		{x509.CertificateInvalidError{Reason: x509.NotAuthorizedToSign}, rtmsg.TLSClientCertFailed(rtmsg.TLSCertInvalid)},
		{errors.New("connection reset"), rtmsg.TLSClientHandshakeFailed},
	}
	for _, c := range cases {
		if got := tlsDialMessage(c.err); got != c.want {
			t.Errorf("%v: получено %q, ожидалось %q", c.err, got, c.want)
		}
	}
}
