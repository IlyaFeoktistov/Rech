package cbackend

import (
	"fmt"
	"strings"

	"github.com/IlyaFeoktistov/Rech/internal/builtins"
	"github.com/IlyaFeoktistov/Rech/internal/rtmsg"
)

// timeUnitCode - rech_time_now_in(единица): текущий момент с эпохи UTC в
// единицах ЕдиницаВремени (builtins.TimeUnitPerSecond - та же таблица, что
// у interp). POSIX - clock_gettime(CLOCK_REALTIME), Windows -
// GetSystemTimePreciseAsFileTime (100-нс тики с 1601 года).
func timeUnitCode() string {
	per := make([]string, len(builtins.TimeUnitPerSecond))
	for i, v := range builtins.TimeUnitPerSecond {
		per[i] = fmt.Sprintf("%dLL", v)
	}
	return fmt.Sprintf(`static long long rech_time_now_in(long long unit) {
    static const long long per_second[] = {%[1]s};
    if (unit < 0 || unit >= (long long)(sizeof(per_second) / sizeof(per_second[0]))) {
        rech_panic_arg("%[2]s");
    }
    long long sec, nsec;
#ifdef _WIN32
    FILETIME ft;
    GetSystemTimePreciseAsFileTime(&ft);
    unsigned long long ticks = ((unsigned long long)ft.dwHighDateTime << 32 | ft.dwLowDateTime) - 116444736000000000ULL;
    sec = (long long)(ticks / 10000000ULL);
    nsec = (long long)(ticks %% 10000000ULL) * 100;
#else
    struct timespec ts;
    clock_gettime(CLOCK_REALTIME, &ts);
    sec = (long long)ts.tv_sec;
    nsec = (long long)ts.tv_nsec;
#endif
    long long p = per_second[unit];
    return sec * p + nsec / (1000000000LL / p);
}

`, strings.Join(per, ", "), escapeCString(rtmsg.TimeUnitInvalid))
}
