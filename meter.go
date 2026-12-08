// This file contains the "brain" of the program: it measures how fast data
// is flowing through each network interface. It knows nothing about windows,
// buttons or colours — that lives in ui.go. Keeping the logic separate from
// the drawing code makes it easier to read and lets us test it (see
// meter_test.go) without opening a window.

// Every Go file starts with a "package" line. All files in the same folder
// that say "package main" belong together, as if they were one big file.
// The special name "main" means "this package builds into a program you can
// run" (as opposed to a library that other code imports).
package main

// "import" lists the other packages this file uses. Packages from the
// standard library have short paths ("fmt", "time"). Third‑party packages
// use their download address as their name.
import (
	"fmt"    // formatted printing, like printf in C or format! in Rust
	"slices" // helpers for slices (Go's growable lists), such as sorting
	"time"   // durations (1 second) and points in time (now)

	// gopsutil reads system information (CPU, memory, network...) on every
	// operating system. We only need its "net" sub-package. Because the
	// standard library also has a package called "net", we give this one a
	// nickname, "psnet", so the two can never be confused.
	psnet "github.com/shirou/gopsutil/v4/net"
)

// sampleInterval says how often the speeds are recalculated.
//
// "const" declares a value that can never change. time.Second is itself a
// constant of type time.Duration, so sampleInterval is a Duration too.
const sampleInterval = time.Second

// Rate holds a download and an upload speed, both in bytes per second.
//
// A "struct" groups several named values (called fields) into one new type.
// Field names that start with a capital letter (Down, Up) are "exported":
// visible to other packages. Lower‑case names are private to this package.
// That one rule replaces the "public"/"private" keywords of other languages.
type Rate struct {
	Down float64 // bytes received per second
	Up   float64 // bytes sent per second
}

// Every Go type has a "zero value": what you get if you create one without
// setting anything. For Rate that is {Down: 0, Up: 0}, which is exactly
// what we want for "no data yet". (In the Rust version this needed
// #[derive(Default)]; in Go it is automatic.)

// counters holds the running byte totals of one interface, as reported by
// the operating system: how many bytes it has received (rx) and sent (tx)
// since the computer started. These numbers only ever grow.
//
// uint64 is an unsigned (never negative) 64-bit integer: big enough to
// count 18 billion gigabytes, so it will not overflow.
type counters struct {
	rx uint64
	tx uint64
}

// Meter remembers everything needed to turn the ever-growing byte totals
// into speeds.
//
// A "map" is Go's built-in dictionary / hash table. map[string]Rate means
// "look up a Rate using a string key" (here the key is the interface name,
// such as "Ethernet" or "Wi-Fi").
type Meter struct {
	// Byte totals per interface at the last sample.
	lastTotals map[string]counters
	// When the last sample was taken.
	lastSample time.Time
	// The current speed of each interface.
	rates map[string]Rate
	// The highest speed seen on each interface since start or the last reset.
	peaks map[string]Rate
	// The name of the interface shown in the window.
	selected string
}

// NewMeter creates a Meter and takes the first reading.
//
// Go has no constructors. By convention a function called NewXxx builds and
// returns a ready-to-use Xxx.
//
// The function returns TWO values: a pointer to a Meter (*Meter) and an
// error. Go has no exceptions: a function that can fail returns an "error"
// as its last result, and the caller must check it. If everything went
// well, the error is nil (Go's word for "nothing").
func NewMeter() (*Meter, error) {
	totals, err := readTotals()
	if err != nil {
		// Wrap the error with some context. The %w verb keeps the original
		// error inside the new one so callers can still inspect it.
		return nil, fmt.Errorf("reading network counters: %w", err)
	}

	// &Meter{...} creates a Meter and gives us its address (a pointer).
	// Using a pointer means everyone who holds it sees and changes the SAME
	// Meter, instead of working on separate copies.
	//
	// make(map[...]...) creates an empty, ready-to-use map. A map that was
	// never made is nil: you can read from it, but writing to it crashes.
	m := &Meter{
		lastTotals: totals,
		lastSample: time.Now(),
		rates:      make(map[string]Rate),
		peaks:      make(map[string]Rate),
		selected:   busiestInterface(totals),
	}
	return m, nil
}

// busiestInterface returns the name of the interface that has moved the
// most data so far: most likely the one the user cares about.
func busiestInterface(totals map[string]counters) string {
	// ":=" declares a new variable and infers its type from the value.
	// best is a string, bestBytes is a uint64.
	best := ""
	bestBytes := uint64(0)

	// "for key, value := range someMap" visits every entry of a map.
	// Note: Go deliberately visits map entries in a RANDOM order, so never
	// rely on the order. Here it does not matter, except for a tie, which
	// is very unlikely with real byte counts.
	for name, c := range totals {
		total := c.rx + c.tx
		if best == "" || total > bestBytes {
			best = name
			bestBytes = total
		}
	}
	return best
}

// Sample recalculates the speeds, but only if at least sampleInterval has
// passed since the previous sample. It is called many times per second by
// the user interface, and does nothing most of the time.
//
// The "(m *Meter)" part before the name makes this a METHOD: a function
// attached to a type. Inside, m is the Meter it was called on, as in
// meter.Sample(). Because m is a pointer, changes made here are visible to
// the caller. (With "(m Meter)" we would change a throwaway copy.)
func (m *Meter) Sample() {
	elapsed := time.Since(m.lastSample)
	if elapsed < sampleInterval {
		return // too early: keep the current numbers
	}

	now, err := readTotals()
	if err != nil {
		// Reading failed (rare, but possible if an adapter disappears at the
		// wrong moment). There is nobody to show an error to in this small
		// window, so we keep the previous numbers and simply try again
		// at the next sample.
		return
	}

	m.update(now, elapsed.Seconds())
}

// update does the actual arithmetic of Sample. It is a separate method so
// the tests can feed it made-up numbers instead of real network counters.
//
// now:  the fresh byte totals of every interface
// secs: how many seconds passed since the previous totals were taken
func (m *Meter) update(now map[string]counters, secs float64) {
	// Start a fresh map of rates. Interfaces that vanished since the last
	// sample are not copied over, so they disappear from the list.
	rates := make(map[string]Rate, len(now)) // len(now) is a size hint

	for name, c := range now {
		// Look up the previous totals of this interface. The "comma ok"
		// form tells us whether the key existed: ok is false for an
		// interface we have never seen before.
		prev, ok := m.lastTotals[name]
		if !ok {
			// New interface: pretend nothing moved, so its first speed is 0
			// instead of "everything it ever transferred, in one second".
			prev = c
		}

		rates[name] = Rate{
			Down: bytesPerSec(saturatingSub(c.rx, prev.rx), secs),
			Up:   bytesPerSec(saturatingSub(c.tx, prev.tx), secs),
		}
	}
	m.rates = rates

	// Update the peaks: for each interface, keep the larger of the old peak
	// and the new rate. Reading a missing key from a map gives the zero
	// value (Rate{0, 0}), so a brand-new interface needs no special case.
	for name, r := range rates {
		peak := m.peaks[name]
		peak.Down = max(peak.Down, r.Down) // max is built into Go (1.21+)
		peak.Up = max(peak.Up, r.Up)
		// peak is a COPY of what was in the map (structs are copied on
		// assignment), so we must store it back.
		m.peaks[name] = peak
	}

	m.lastTotals = now
	m.lastSample = time.Now()
}

// Current returns the current speed of the selected interface.
// If there is no data yet, the zero Rate (0 and 0) comes back.
func (m *Meter) Current() Rate { return m.rates[m.selected] }

// Peak returns the highest speed seen on the selected interface.
func (m *Meter) Peak() Rate { return m.peaks[m.selected] }

// ResetPeak forgets the highest speed of the selected interface.
// delete is a built-in function that removes a key from a map. Deleting a
// key that is not there is allowed and does nothing.
func (m *Meter) ResetPeak() { delete(m.peaks, m.selected) }

// NextSample returns the moment the next sample is due: one sampleInterval
// after the last one. The user interface uses it to know when to redraw.
func (m *Meter) NextSample() time.Time { return m.lastSample.Add(sampleInterval) }

// Selected returns the name of the interface being shown.
func (m *Meter) Selected() string { return m.selected }

// Select changes which interface is shown.
func (m *Meter) Select(name string) { m.selected = name }

// Interfaces returns the names of all known interfaces, sorted
// alphabetically so the list in the window does not jump around.
func (m *Meter) Interfaces() []string {
	// []string is a "slice": a growable list of strings. We create it empty,
	// with room reserved for len(m.lastTotals) names to avoid re-allocating.
	names := make([]string, 0, len(m.lastTotals))
	for name := range m.lastTotals { // only the key is needed here
		names = append(names, name) // append returns the (possibly moved) slice
	}
	slices.Sort(names) // sorts the slice in place, A to Z
	return names
}

// readTotals asks the operating system for the byte totals of every
// network interface and returns them in a map keyed by interface name.
func readTotals() (map[string]counters, error) {
	// IOCounters(true) means "one entry PER interface" (false would add
	// everything up into a single entry).
	stats, err := psnet.IOCounters(true)
	if err != nil {
		return nil, err
	}

	totals := make(map[string]counters, len(stats))
	// When we only need the value, not the index, we write "_" for the
	// index. "_" is the blank identifier: "I know there is a value here and
	// I don't care about it". Go refuses to compile unused variables, so
	// "_" is how you say that on purpose.
	for _, s := range stats {
		totals[s.Name] = counters{rx: s.BytesRecv, tx: s.BytesSent}
	}
	return totals, nil
}

// saturatingSub returns a-b, or 0 if b is larger than a.
//
// Unsigned integers cannot go negative: in Go, 3-5 with uint64 values
// "wraps around" to 18446744073709551614, which would show up as an absurd
// speed. That can happen if a network adapter is reset and its counters
// restart from zero. Rust has saturating_sub built in; in Go we write it.
func saturatingSub(a, b uint64) uint64 {
	if b > a {
		return 0
	}
	return a - b
}

// bytesPerSec turns "bytes moved during secs seconds" into a speed.
//
// Go never converts between number types on its own: a uint64 cannot be
// divided by a float64 until we explicitly convert it with float64(...).
// It is a bit more typing, but it means no surprises.
func bytesPerSec(bytes uint64, secs float64) float64 {
	if secs <= 0 {
		return 0 // avoid dividing by zero
	}
	return float64(bytes) / secs
}

// formatRate turns a speed in bytes/s into text such as "  12.3 kB/s",
// "  4.56 MB/s" or "  1.20 GB/s". It uses decimal units (1 kB = 1000
// bytes), like the Rust version and like most network tools.
//
// fmt.Sprintf builds a string from a template. In "%6.1f":
//   - % starts a placeholder
//   - 6 is the minimum width, padded with spaces on the left, so the
//     numbers line up in the window and the text doesn't jitter
//   - .1 means one digit after the decimal point
//   - f means "floating-point number"
func formatRate(bps float64) string {
	// A "switch" with no value after it is a tidy chain of if / else if:
	// the first case that is true runs, and the others are skipped.
	// (Unlike C, there is no "fall through" to the next case.)
	switch {
	case bps < 1e6: // 1e6 is scientific notation for 1,000,000
		return fmt.Sprintf("%6.1f kB/s", bps/1e3)
	case bps < 1e9:
		return fmt.Sprintf("%6.2f MB/s", bps/1e6)
	default:
		return fmt.Sprintf("%6.2f GB/s", bps/1e9)
	}
}
