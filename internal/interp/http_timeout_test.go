package interp

import (
	"strings"
	"testing"
	"time"

	"github.com/IlyaFeoktistov/Rech/internal/testprogs"
)

func TestRunHTTPRequestTimeout(t *testing.T) {
	port := testprogs.SlowHTTPServer(t, 600*time.Millisecond)
	if got := strings.TrimSpace(runSrc(t, testprogs.TimeoutProgram(port))); got != testprogs.TimeoutProgramWant {
		t.Fatalf("получено %q", got)
	}
}
