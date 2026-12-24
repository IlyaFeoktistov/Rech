package cbackend

import (
	"io/fs"
	"path/filepath"
	"strings"
	"testing"

	"github.com/IlyaFeoktistov/Rech/internal/frontend"
	"github.com/IlyaFeoktistov/Rech/internal/module"
	"github.com/IlyaFeoktistov/Rech/internal/semantic"
)

// Один и тот же исходник - один и тот же C (кэш сборки, toolchain/
// buildcache.go, ищет по тексту C): порядок обхода map в Go случаен на
// каждом обходе, поэтому каждый пример генерируется несколько раз.
func TestGeneratedCIsDeterministic(t *testing.T) {
	root, err := filepath.Abs("../../../examples")
	if err != nil {
		t.Fatal(err)
	}
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".rech") {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		t.Run(rel, func(t *testing.T) {
			first := generateForDeterminism(t, path)
			for range 3 {
				if generateForDeterminism(t, path) != first {
					t.Fatal("сгенерированный C отличается между запусками")
				}
			}
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func generateForDeterminism(t *testing.T, path string) string {
	t.Helper()
	loaded, err := module.Load(path, frontend.NewFrontend())
	if err != nil {
		t.Skip(err)
	}
	prog, err := loaded.Link()
	if err != nil {
		t.Skip(err)
	}
	irProg, err := semantic.Analyze(prog)
	if err != nil {
		t.Skip(err)
	}
	src, err := GenerateFromIR(irProg)
	if err != nil {
		t.Skip(err) // модуль без "главная"
	}
	return src
}
