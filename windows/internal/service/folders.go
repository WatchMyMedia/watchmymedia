package service

// NotOursError is a folder WatchMyMedia won't use: a link, a file, or a
// folder another account made (secureDir). Its message names the folder
// and the fix.
type NotOursError struct {
	Dir, Why, Fix string
}

func (e *NotOursError) Error() string {
	return e.Dir + " " + e.Why + ", so WatchMyMedia won't keep its files there. " + e.Fix
}
