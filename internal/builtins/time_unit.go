package builtins

// TimeUnitEnum - встроенное перечисление точности "время(единица)".
const TimeUnitEnum = "ЕдиницаВремени"

// Члены ЕдиницаВремени - индексы TimeUnitPerSecond.
const (
	TimeUnitSeconds = iota
	TimeUnitMillis
	TimeUnitMicros
	TimeUnitNanos
)

// TimeUnits - члены ЕдиницаВремени по имени.
var TimeUnits = map[string]int64{
	"Секунды":      TimeUnitSeconds,
	"Миллисекунды": TimeUnitMillis,
	"Микросекунды": TimeUnitMicros,
	"Наносекунды":  TimeUnitNanos,
}

// TimeUnitPerSecond - сколько единиц в секунде, по индексу члена.
var TimeUnitPerSecond = []int64{1, 1_000, 1_000_000, 1_000_000_000}
