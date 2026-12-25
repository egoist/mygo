//go:build windows

package mygo

// A probe, not to be merged: what a reader sees of a file renamed into
// place on Windows, as TestLaunchExecutable reads its child's report.

import (
	"errors"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func zzSeconds() time.Duration {
	n, _ := strconv.Atoi(os.Getenv("PROBE_SECONDS"))
	if n <= 0 {
		n = 20
	}
	return time.Duration(n) * time.Second
}

func zzErr(err error) string {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		if no, ok := pe.Err.(syscall.Errno); ok {
			return fmt.Sprintf("%s: errno %d (%v)", pe.Op, uintptr(no), no)
		}
	}
	return err.Error()
}

// TestZZReportRace renames a file into place while this goroutine waits
// for it as the launch test did: until os.Stat finds it, then reading it.
// It looks for the file without a pause, and then as wait.Until pauses,
// with the rename anywhere in that wait.
func TestZZReportRace(t *testing.T) {
	for _, how := range []string{"at once", "as wait.Until polls"} {
		dir := t.TempDir()
		var rounds, early, refused, afterReturn int
		var longest time.Duration
		var lasting [5]int // <0.1ms <1ms <5ms <20ms more
		errs := map[string]int{}
		end := time.Now().Add(zzSeconds() / 2)
		for i := 0; time.Now().Before(end); i++ {
			report := filepath.Join(dir, "report"+strconv.Itoa(i))
			if err := os.WriteFile(report+".tmp", []byte("{}"), 0o600); err != nil {
				t.Fatal(err)
			}
			var returned atomic.Bool
			done := make(chan error, 1)
			go func() {
				if how != "at once" {
					time.Sleep(time.Duration(rand.IntN(20000)) * time.Microsecond)
				}
				err := os.Rename(report+".tmp", report)
				returned.Store(true)
				done <- err
			}()
			pause := time.Millisecond
			for {
				if _, err := os.Stat(report); err == nil {
					break
				}
				if how != "at once" {
					time.Sleep(pause)
					pause = min(2*pause, 20*time.Millisecond)
				}
			}
			if !returned.Load() {
				early++
			}
			found := time.Now()
			failed := 0
			for {
				after := returned.Load()
				_, err := os.ReadFile(report)
				if err == nil {
					break
				}
				errs[zzErr(err)]++
				if failed == 0 {
					refused++
					if after {
						afterReturn++
					}
				}
				failed++
			}
			if failed > 0 {
				d := time.Since(found)
				longest = max(longest, d)
				switch {
				case d < 100*time.Microsecond:
					lasting[0]++
				case d < time.Millisecond:
					lasting[1]++
				case d < 5*time.Millisecond:
					lasting[2]++
				case d < 20*time.Millisecond:
					lasting[3]++
				default:
					lasting[4]++
				}
			}
			rounds++
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			os.Remove(report)
		}
		fmt.Printf("PROBE report read %s: %d renames, found before os.Rename returned in %d, first read refused in %d (%d of them after it returned), longest %v, lasting <0.1ms <1ms <5ms <20ms more: %v, errors %v\n",
			how, rounds, early, refused, afterReturn, longest, lasting, errs)
	}
}
