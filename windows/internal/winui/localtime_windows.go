package winui

import (
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The PC's own words for a date and a time of day: Windows formats them as
// the person chose in Settings › Time & language, for their locale.
var (
	getDateFormatEx = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetDateFormatEx")
	getTimeFormatEx = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetTimeFormatEx")
)

func systemTime(t time.Time) windows.Systemtime {
	t = t.Local()
	return windows.Systemtime{Year: uint16(t.Year()), Month: uint16(t.Month()), DayOfWeek: uint16(t.Weekday()), Day: uint16(t.Day()),
		Hour: uint16(t.Hour()), Minute: uint16(t.Minute()), Second: uint16(t.Second())}
}

// localFormat calls GetDateFormatEx or GetTimeFormatEx for the person's
// locale with flags, or gives fallback when Windows can't.
func localFormat(proc *windows.LazyProc, flags uint32, t time.Time, fallback string) string {
	st := systemTime(t)
	var buf [128]uint16
	args := []uintptr{0, uintptr(flags), uintptr(unsafe.Pointer(&st)), 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf))}
	if proc == getDateFormatEx {
		args = append(args, 0) // the calendar
	}
	if n, _, _ := proc.Call(args...); n == 0 {
		return t.Local().Format(fallback)
	}
	return windows.UTF16ToString(buf[:])
}

// localTime is a time of day as the PC words it, without seconds.
func localTime(t time.Time) string {
	return localFormat(getTimeFormatEx, 0x2 /* TIME_NOSECONDS */, t, "15:04")
}

// localDateTime is a date and a time as the PC words them.
func localDateTime(t time.Time) string {
	return localFormat(getDateFormatEx, 0x1 /* DATE_SHORTDATE */, t, "2 Jan 2006") + ", " + localTime(t)
}
