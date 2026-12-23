package cbackend

import (
	"testing"
	"time"

	"github.com/IlyaFeoktistov/Rech/internal/testprogs"
)

func TestGeneratedHTTPRequestTimeout(t *testing.T) {
	port := testprogs.SlowHTTPServer(t, 600*time.Millisecond)
	if got := runGeneratedC(t, generateFromSrc(t, testprogs.TimeoutProgram(port)), "-lssl", "-lcrypto"); got != testprogs.TimeoutProgramWant {
		t.Fatalf("получено %q", got)
	}
}

func TestGeneratedHTTPRequestStream(t *testing.T) {
	port := testprogs.StreamHTTPServer(t)
	if got := runGeneratedC(t, generateFromSrc(t, testprogs.StreamProgram(port)), "-lssl", "-lcrypto"); got != testprogs.StreamProgramWant {
		t.Fatalf("получено %q", got)
	}
}
