//go:build race

package logline

// raceEnabled is true under the race detector, whose slowdown makes speed
// budgets meaningless.
const raceEnabled = true
