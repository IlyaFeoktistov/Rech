package cbackend

import (
	"testing"

	"github.com/IlyaFeoktistov/Rech/internal/testprogs"
)

func TestDBParamsPanicInvalidArgument(t *testing.T) {
	src, err := testprogs.DBParamsProgram()
	if err != nil {
		t.Fatal(err)
	}
	if got := runGeneratedC(t, generateFromSrc(t, src), "-lsqlite3"); got != testprogs.DBParamsWant {
		t.Fatalf("получено:\n%s\nожидалось:\n%s", got, testprogs.DBParamsWant)
	}
}
