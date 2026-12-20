package winui

// untilDone runs a switch's step until it is done, and again each time it
// failed and the person chose Try again, all within the one switch that
// holds the tray's switching flag: a Try again that started a second
// switch would find the flag still held by the first, and do nothing.
func untilDone(try func() (done, again bool)) bool {
	for {
		done, again := try()
		if done {
			return true
		}
		if !again {
			return false
		}
	}
}
