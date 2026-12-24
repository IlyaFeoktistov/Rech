package interp

import (
	"strings"
	"testing"

	"github.com/IlyaFeoktistov/Rech/internal/testprogs"
)

func TestDBParamsPanicInvalidArgument(t *testing.T) {
	src, err := testprogs.DBParamsProgram()
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(runSrc(t, src)); got != testprogs.DBParamsWant {
		t.Fatalf("получено:\n%s\nожидалось:\n%s", got, testprogs.DBParamsWant)
	}
}
