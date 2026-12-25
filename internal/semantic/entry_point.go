package semantic

import "github.com/IlyaFeoktistov/Rech/internal/diagnostics"

// EntryPointName - функция - точка входа программы.
const EntryPointName = "главная"

// MissingEntryPoint - ошибка программы без точки входа (не библиотеки);
// общая для обоих бэкендов.
func MissingEntryPoint() error {
	return diagnostics.New(CodeEntityDecl, diagnostics.Position{}, "в программе не найдена функция %q - она служит точкой входа", EntryPointName).
		WithHint("объявите \"функция %s\" или напишите инструкции на верхнем уровне файла", EntryPointName)
}
