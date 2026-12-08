// Automated tests for meter.go. Run them with:
//
//	go test ./...
//
// Go has testing built in. The rules are simple:
//   - test code lives in files whose names end in _test.go (they are left
//     out of the normal program);
//   - each test is a function named TestXxx that takes a *testing.T;
//   - calling t.Errorf reports a failure (and the test keeps going), while
//     t.Fatalf reports a failure and stops that test immediately.
package main

import (
	"slices"
	"testing"
)

// TestFormatRate uses a "table-driven test", the most common style in Go:
// a list of inputs with their expected outputs, checked in one loop.
// Adding a new case is one more line in the table.
func TestFormatRate(t *testing.T) {
	// A slice of anonymous structs: each element has an input and the
	// expected result. The struct type is written once, inline.
	cases := []struct {
		bps  float64
		want string
	}{
		{0, "   0.0 kB/s"},
		{1234, "   1.2 kB/s"},
		{999_999, "1000.0 kB/s"}, // underscores make big numbers readable
		{1_000_000, "  1.00 MB/s"},
		{12_345_678, " 12.35 MB/s"},
		{2_500_000_000, "  2.50 GB/s"},
	}

	for _, c := range cases {
		got := formatRate(c.bps)
		if got != c.want {
			// %q prints a string in quotes, so spaces are visible.
			t.Errorf("formatRate(%v) = %q, want %q", c.bps, got, c.want)
		}
	}
}

func TestSaturatingSub(t *testing.T) {
	if got := saturatingSub(10, 3); got != 7 {
		t.Errorf("saturatingSub(10, 3) = %d, want 7", got)
	}
	// The important case: a counter that went backwards (adapter reset).
	if got := saturatingSub(3, 10); got != 0 {
		t.Errorf("saturatingSub(3, 10) = %d, want 0", got)
	}
}

// newTestMeter builds a Meter by hand, without touching the real network,
// so the tests always give the same result on every computer.
func newTestMeter(totals map[string]counters) *Meter {
	return &Meter{
		lastTotals: totals,
		rates:      make(map[string]Rate),
		peaks:      make(map[string]Rate),
		selected:   busiestInterface(totals),
	}
}

func TestUpdateComputesRatesAndPeaks(t *testing.T) {
	m := newTestMeter(map[string]counters{
		"eth":  {rx: 1000, tx: 500},
		"wifi": {rx: 10, tx: 10},
	})

	if m.Selected() != "eth" {
		t.Fatalf("selected %q, want the busiest interface %q", m.Selected(), "eth")
	}

	// Two seconds later, eth has received 4000 more bytes and sent 1000 more.
	m.update(map[string]counters{
		"eth":  {rx: 5000, tx: 1500},
		"wifi": {rx: 10, tx: 10},
	}, 2)

	want := Rate{Down: 2000, Up: 500} // bytes per second
	if got := m.Current(); got != want {
		t.Errorf("Current() = %+v, want %+v", got, want) // %+v shows field names
	}
	if got := m.Peak(); got != want {
		t.Errorf("Peak() = %+v, want %+v", got, want)
	}

	// One second later the speed drops. The current rate follows it, but
	// the peak must keep the old, higher value.
	m.update(map[string]counters{
		"eth":  {rx: 5100, tx: 1600},
		"wifi": {rx: 10, tx: 10},
	}, 1)

	if got, want := m.Current(), (Rate{Down: 100, Up: 100}); got != want {
		t.Errorf("Current() = %+v, want %+v", got, want)
	}
	if got := m.Peak(); got != want {
		t.Errorf("Peak() after slowdown = %+v, want %+v", got, want)
	}

	// After a reset the peak is zero again.
	m.ResetPeak()
	if got := m.Peak(); got != (Rate{}) {
		t.Errorf("Peak() after reset = %+v, want zero", got)
	}
}

func TestUpdateHandlesNewAndResetInterfaces(t *testing.T) {
	m := newTestMeter(map[string]counters{"eth": {rx: 1000, tx: 1000}})

	m.update(map[string]counters{
		"eth": {rx: 0, tx: 0},             // counters restarted from zero
		"vpn": {rx: 999_999, tx: 999_999}, // an interface we've never seen
	}, 1)

	for _, name := range []string{"eth", "vpn"} {
		m.Select(name)
		if got := m.Current(); got != (Rate{}) {
			t.Errorf("%s: Current() = %+v, want zero", name, got)
		}
	}

	// The interface list must contain both names, sorted.
	if got, want := m.Interfaces(), []string{"eth", "vpn"}; !slices.Equal(got, want) {
		t.Errorf("Interfaces() = %v, want %v", got, want)
	}
}

// TestReadTotals checks that the real operating-system call works on this
// machine. It does not check numbers (they change all the time), only that
// there is no error.
func TestReadTotals(t *testing.T) {
	totals, err := readTotals()
	if err != nil {
		t.Fatalf("readTotals() failed: %v", err)
	}
	// t.Logf output is shown with "go test -v".
	t.Logf("found %d network interfaces", len(totals))
}
