// Package testprogs - программы на Rech с эталонным выводом для тестов
// обоих backend'ов: "имя.rech" запускается и cbackend, и interp, вывод
// сверяется с "имя.out" - одна программа проверяет и поведение, и
// совпадение backend'ов. Каталог "проекты/имя/" - многофайловая программа
// (главный файл "главный.rech", вывод - "проекты/имя.out"): проходит через
// линковку модулей, как настоящая сборка.
package testprogs

import (
	"embed"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

//go:embed *.rech *.out проекты websocket бд
var files embed.FS

// projectsDir - каталог многофайловых программ, projectEntry - главный файл.
const (
	projectsDir  = "проекты"
	projectEntry = "главный.rech"
)

// Project - многофайловая программа и её ожидаемый вывод.
type Project struct {
	Name string
	Want string
}

// Projects - все многофайловые программы в порядке имён.
func Projects() ([]Project, error) {
	entries, err := fs.ReadDir(files, projectsDir)
	if err != nil {
		return nil, err
	}
	var out []Project
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		want, err := files.ReadFile(path.Join(projectsDir, e.Name()+".out"))
		if err != nil {
			return nil, err
		}
		out = append(out, Project{Name: e.Name(), Want: strings.TrimSpace(string(want))})
	}
	return out, nil
}

// Write раскладывает файлы проекта в dir и возвращает путь главного файла.
func (p Project) Write(dir string) (string, error) {
	src := path.Join(projectsDir, p.Name)
	entries, err := fs.ReadDir(files, src)
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		data, err := files.ReadFile(path.Join(src, e.Name()))
		if err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(dir, e.Name()), data, 0o600); err != nil {
			return "", err
		}
	}
	return filepath.Join(dir, projectEntry), nil
}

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

// DBParamsProgram - "бд/параметры.rech": паники НеверныйАргумент у
// запросить/выполнить и ОшибкаБД; нужна SQLite (-lsqlite3 у C).
func DBParamsProgram() (string, error) {
	src, err := files.ReadFile("бд/параметры.rech")
	return string(src), err
}

// DBParamsWant - вывод DBParamsProgram.
const DBParamsWant = "мало параметров: недостаточно параметров БД для количества \"?\" в запросе\nнедопустимый тип: НеверныйАргумент\nошибка СУБД: ОшибкаБД"
