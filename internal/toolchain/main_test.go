package toolchain

import (
	"os"
	"testing"
)

// Кэш сборки выключен: тесты с поддельным компилятором не должны получать
// чужой бинарник из кэша и писать в кэш пользователя. Тесты кэша
// (buildcache_test.go) включают его сами.
func TestMain(m *testing.M) {
	os.Setenv(buildCacheEnv, "off")
	os.Exit(m.Run())
}
