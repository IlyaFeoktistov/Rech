package cbackend

import (
	"fmt"
	"strings"
)

// cSection - кусок C-файла в таблице assembleSource. Порядок вывода -
// порядок в таблице; after перечисляет секции, которые C должен увидеть
// раньше этой (объявления, на которые ссылается её код), и проверяется
// checkSectionOrder при каждой сборке.
type cSection struct {
	name  string
	after []string
	// when - условие вывода; nil - всегда. Вычисляется в момент вывода:
	// код более ранних секций может выставлять флаги ctx для поздних.
	when func() bool
	code func() (string, error)
	// bare - без "\n" после кода.
	bare bool
}

// lit - секция с готовым текстом.
func lit(s string) func() (string, error) {
	return func() (string, error) { return s, nil }
}

// text - секция, текст которой строится только при выводе.
func text(f func() string) func() (string, error) {
	return func() (string, error) { return f(), nil }
}

// builderSection - кусок, накопленный в strings.Builder при генерации
// функций; пустой не выводится. Длина и текст читаются в момент вывода:
// часть кусков (ctx.zeroFuncs и т. п.) дописывается кодом более ранних
// секций.
func builderSection(name string, b *strings.Builder, after ...string) cSection {
	return cSection{
		name:  name,
		after: after,
		when:  func() bool { return b.Len() > 0 },
		code:  func() (string, error) { return b.String(), nil },
	}
}

// stringSection - то же для готовой строки.
func stringSection(name, s string, after ...string) cSection {
	return cSection{name: name, after: after, when: func() bool { return s != "" }, code: lit(s)}
}

// checkSectionOrder - каждое имя в after существует и стоит в таблице
// раньше секции, которая на него ссылается; имена не повторяются.
func checkSectionOrder(sections []cSection) error {
	pos := make(map[string]int, len(sections))
	for i, s := range sections {
		if _, dup := pos[s.name]; dup {
			return fmt.Errorf("секция C-файла %q объявлена дважды", s.name)
		}
		pos[s.name] = i
	}
	for i, s := range sections {
		for _, dep := range s.after {
			j, ok := pos[dep]
			if !ok {
				return fmt.Errorf("секция C-файла %q ссылается на неизвестную секцию %q", s.name, dep)
			}
			if j >= i {
				return fmt.Errorf("секция C-файла %q должна идти после %q", s.name, dep)
			}
		}
	}
	return nil
}

// writeSections выводит секции по порядку таблицы.
func writeSections(sb *strings.Builder, sections []cSection) error {
	if err := checkSectionOrder(sections); err != nil {
		return err
	}
	for _, s := range sections {
		if s.when != nil && !s.when() {
			continue
		}
		code, err := s.code()
		if err != nil {
			return err
		}
		sb.WriteString(code)
		if !s.bare {
			sb.WriteString("\n")
		}
	}
	return nil
}
