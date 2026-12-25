package protoimport

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/IlyaFeoktistov/Rech/internal/frontend"
	"github.com/IlyaFeoktistov/Rech/internal/module"
	"github.com/IlyaFeoktistov/Rech/internal/semantic"
)

// Сгенерированный файл - готовый исходник Rech: проходит разбор и
// семантический анализ вместе с кодом, который им пользуется.
func TestImportOutputCompiles(t *testing.T) {
	dir := t.TempDir()
	path := writeProto(t, dir, "a.proto", `
syntax = "proto3";

enum Role {
  ROLE_UNKNOWN = 0;
  ROLE_ADMIN = 1;
}

message User {
  string name = 1;
  Role role = 2;
  repeated int64 ids = 3;
}
`)
	out, err := Import(path)
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	src := out + `
функция главная
{
    User п = новая User(name: "Аня", role: Role.ROLE_ADMIN, ids: [1, 2])
    Список<Байт> байты = сериализовать PROTOBUF п
    User обратно = разобрать PROTOBUF байты как User
    утверждать обратно.role == Role.ROLE_ADMIN
}
`
	rechPath := filepath.Join(dir, "контракт.rech")
	if err := os.WriteFile(rechPath, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	loaded, err := module.Load(rechPath, frontend.NewFrontend())
	if err != nil {
		t.Fatalf("разбор сгенерированного файла: %v\n%s", err, src)
	}
	prog, err := loaded.Link()
	if err != nil {
		t.Fatalf("компоновка: %v", err)
	}
	if _, err := semantic.Analyze(prog); err != nil {
		t.Fatalf("семантический анализ: %v\n%s", err, src)
	}
}
