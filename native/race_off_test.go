//go:build !race

package native

// raceEnabled says the race detector is on, which allocates as code runs.
const raceEnabled = false
