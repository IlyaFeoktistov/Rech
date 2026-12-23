// Package testprogs - программы на Rech с эталонным выводом для тестов
// обоих backend'ов: "имя.rech" запускается и cbackend, и interp, вывод
// сверяется с "имя.out" - одна программа проверяет и поведение, и
// совпадение backend'ов.
package testprogs

import (
	"embed"
	"io/fs"
	"strings"
)

//go:embed *.rech *.out
var files embed.FS

// Program - программа и её ожидаемый вывод.
type Program struct {
	Name   string
	Source string
	Want   string
}

// All - все программы пакета в порядке имён.
func All() ([]Program, error) {
	names, err := fs.Glob(files, "*.rech")
	if err != nil {
		return nil, err
	}
	out := make([]Program, 0, len(names))
	for _, name := range names {
		src, err := files.ReadFile(name)
		if err != nil {
			return nil, err
		}
		base := strings.TrimSuffix(name, ".rech")
		want, err := files.ReadFile(base + ".out")
		if err != nil {
			return nil, err
		}
		out = append(out, Program{Name: base, Source: string(src), Want: strings.TrimSpace(string(want))})
	}
	return out, nil
}
