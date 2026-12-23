package interp

import (
	"strings"
	"testing"

	"github.com/IlyaFeoktistov/Rech/internal/testprogs"
)

func TestRunProgramsMatchExpectedOutput(t *testing.T) {
	progs, err := testprogs.All()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range progs {
		t.Run(p.Name, func(t *testing.T) {
			if got := strings.TrimSpace(runSrc(t, p.Source)); got != p.Want {
				t.Fatalf("получено:\n%s\nожидалось:\n%s", got, p.Want)
			}
		})
	}
}
