package cbackend

import (
	"testing"

	"github.com/IlyaFeoktistov/Rech/internal/testprogs"
)

func TestDBProgramsMatchExpectedOutput(t *testing.T) {
	progs, err := testprogs.DBPrograms()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range progs {
		t.Run(p.Name, func(t *testing.T) {
			if got := runGeneratedC(t, generateFromSrc(t, p.Source), "-lsqlite3"); got != p.Want {
				t.Fatalf("получено:\n%s\nожидалось:\n%s", got, p.Want)
			}
		})
	}
}
