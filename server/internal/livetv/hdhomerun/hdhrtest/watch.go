package hdhrtest

import "time"

// Watch watches for as short a time as the clock can tell. Windows' moves in
// steps of up to 16 ms, so what starts and ends within one of them took no
// time at all.
func Watch() {
	for from := time.Now(); !time.Now().After(from); {
		time.Sleep(time.Millisecond)
	}
}
