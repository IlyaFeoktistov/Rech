package semantic

import "github.com/IlyaFeoktistov/Rech/internal/ir"

// httpStreamFuncName - "запрос_потоком(запрос, обработчик): Ответ": тело
// ответа отдаётся обработчику порциями по мере прихода.
const httpStreamFuncName = "запрос_потоком"

// httpStreamCallable - тип обработчика: Вызываемый(Строка): Ничто.
var httpStreamCallable = ir.CallableType([]ir.Type{ir.TypeString}, nil)
