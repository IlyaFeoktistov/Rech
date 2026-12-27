package semantic

import (
	"strings"
	"testing"
)

const elemHeader = `структура Пара
{
    имеет:
        Целое a
}

функция создать(): Список<Пара>
{
    вернуть [новая Пара(a: 1)]
}
`

func TestAnalyzeElementFieldAssign(t *testing.T) {
	if _, err := AnalyzeSource(t, elemHeader+`
функция главная
{
    Список<Пара> сп = [новая Пара(a: 1)]
    сп[0].a = 7
    сп.получить(0).a += 1
    сп[0].a++
    Словарь<Строка, Пара> д = новый Словарь<Строка, Пара>()
    д["к"] = новая Пара(a: 1)
    д["к"].a = 5
}
`); err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	_, err := AnalyzeSource(t, elemHeader+"\nфункция главная\n{\n    создать().получить(0).a = 1\n}\n")
	if err == nil || !strings.Contains(err.Error(), "коллекция должна быть переменной или полем") {
		t.Fatalf("ожидалась ошибка про коллекцию-результат вызова, получено %v", err)
	}
}

// TestAnalyzeNestedElementFieldAssign - цепочка индексов любой длины.
func TestAnalyzeNestedElementFieldAssign(t *testing.T) {
	if _, err := AnalyzeSource(t, elemHeader+`
функция главная
{
    Пара[][][] куб = [[[новая Пара(a: 1)]]]
    куб[0][0][0].a = 7
    куб[0][0][0].a += 1
    Целое[][] м = [[1]]
    м[0][0] = 5
}
`); err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
}

// TestAnalyzeElementFieldChainAssign - цепочка полей после индекса и
// элементы-сущности; чтение поля через "[...]" - ошибка с подсказкой.
func TestAnalyzeElementFieldChainAssign(t *testing.T) {
	const header = `структура Отрезок
{
    имеет:
        Пара начало
}

сущность Узел
{
    имеет:
        Целое a
        Пара место
}
`
	if _, err := AnalyzeSource(t, elemHeader+header+`
функция главная
{
    Список<Отрезок> отрезки = [новый Отрезок(новая Пара(a: 1))]
    отрезки[0].начало.a = 7
    отрезки[0].начало.a += 1
    отрезки[0].начало.a++
    Список<Узел> узлы = [новый Узел(a: 1, место: новая Пара(a: 1))]
    узлы[0].a = 5
    узлы[0].место.a--
}
`); err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	_, err := AnalyzeSource(t, elemHeader+header+"\nфункция главная\n{\n    Список<Узел> узлы = []\n    вывести узлы[0].a\n}\n")
	if err == nil || !strings.Contains(err.Error(), "м[i]?.a") || !strings.Contains(err.Error(), "получить(...)") {
		t.Fatalf("ожидалась подсказка про \"?.\" и получить(...), получено %v", err)
	}
}
