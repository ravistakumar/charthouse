//go:build unix

package md

import (
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestSanitizeNestedOpenersLinear checks growth, not a time limit: 16x the
// input costs about 16x the work when Sanitize is linear and about 256x when
// it is quadratic. It measures the process's CPU time rather than wall-clock
// time, so a busy machine or a slow CI runner does not make it fail, and
// keeps the cheapest of five runs to leave out garbage collection spikes.
func TestSanitizeNestedOpenersLinear(t *testing.T) {
	cheapest := func(s string) time.Duration {
		best := time.Duration(1<<63 - 1)
		for range 5 {
			start := cpuTime(t)
			if out := Sanitize(s); strings.Contains(out, "<!--") {
				t.Fatal("opener survived")
			}
			best = min(best, cpuTime(t)-start)
		}
		return max(best, time.Microsecond)
	}
	small, large := cheapest(nestedOpeners(12500)), cheapest(nestedOpeners(200000))
	ratio := float64(large) / float64(small)
	t.Logf("16x the input took %.1fx the CPU time (%v vs %v)", ratio, large, small)
	if ratio > 64 {
		t.Fatalf("16x the input took %.0fx the CPU time: not linear", ratio)
	}
}

// cpuTime is the user and system CPU time this process has used so far.
func cpuTime(t *testing.T) time.Duration {
	t.Helper()
	var ru syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &ru); err != nil {
		t.Fatal(err)
	}
	return time.Duration(ru.Utime.Nano() + ru.Stime.Nano())
}
