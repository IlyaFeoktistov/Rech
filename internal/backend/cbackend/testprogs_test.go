package cbackend

import (
	"testing"

	"github.com/IlyaFeoktistov/Rech/internal/frontend"
	"github.com/IlyaFeoktistov/Rech/internal/module"
	"github.com/IlyaFeoktistov/Rech/internal/semantic"
	"github.com/IlyaFeoktistov/Rech/internal/testprogs"
)

func TestGeneratedProgramsMatchExpectedOutput(t *testing.T) {
	progs, err := testprogs.All()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range progs {
		t.Run(p.Name, func(t *testing.T) {
			if got := runGeneratedC(t, generateFromSrc(t, p.Source)); got != p.Want {
				t.Fatalf("получено:\n%s\nожидалось:\n%s", got, p.Want)
			}
		})
	}
}

// Многофайловые программы internal/testprogs - с линковкой модулей, как
// настоящая сборка.
func TestGeneratedProjectsMatchExpectedOutput(t *testing.T) {
	projects, err := testprogs.Projects()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range projects {
		t.Run(p.Name, func(t *testing.T) {
			entry, err := p.Write(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			loaded, err := module.Load(entry, frontend.NewFrontend())
			if err != nil {
				t.Fatal(err)
			}
			prog, err := loaded.Link()
			if err != nil {
				t.Fatal(err)
			}
			irProg, err := semantic.Analyze(prog)
			if err != nil {
				t.Fatal(err)
			}
			src, err := GenerateFromIR(irProg)
			if err != nil {
				t.Fatal(err)
			}
			if got := runGeneratedC(t, src); got != p.Want {
				t.Fatalf("получено:\n%s\nожидалось:\n%s", got, p.Want)
			}
		})
	}
}
