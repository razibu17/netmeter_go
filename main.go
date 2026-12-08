// Net Meter: a tiny always-on-top window that shows the current and maximum
// download/upload speed of a network interface.
//
// This is a Go port of a Rust program. The code is split over several files,
// which all belong to the same package ("main") and are compiled together:
//
//	main.go          starting point: creates the window, runs the event loop
//	meter.go         measures the network speeds (no GUI code at all)
//	ui.go            draws the window and handles clicks
//	hover_windows.go detects the mouse over the window (Windows only)
//	hover_other.go   the same, for every other operating system
//	meter_test.go    automated tests for meter.go
//
// A good reading order for a beginner: meter.go, main.go, ui.go, then the
// hover files. See README.md for how to build and run.

// The line below is a "go:generate" directive. It does nothing during a
// normal build; it runs only when you type "go generate". This one embeds
// assets/icon.ico (plus a Windows "manifest") into the .syso files next to
// this file. Go automatically links .syso files into the program, which
// gives the .exe its icon in Explorer and in the taskbar.
//
//go:generate go run github.com/tc-hib/go-winres@v0.3.3 simply --icon assets/icon.ico --manifest gui

package main

import (
	"log" // simple logging: print an error and exit
	"os"  // operating-system features, such as exiting the program

	"gioui.org/app"
	"gioui.org/op"
)

// main is where every Go program starts.
func main() {
	// Take the first network reading before opening the window.
	meter, err := NewMeter()
	if err != nil {
		// log.Fatal prints the message and stops the program (exit code 1).
		log.Fatal(err)
	}

	// Create the window object. new(app.Window) is all it takes; the real
	// window appears on screen the first time we ask it for an event.
	w := new(app.Window)
	w.Option(
		app.Title("Net Meter"), // shown in the taskbar
		// A first guess at the size. The real height is calculated by
		// ui.go after the first frame, from the actual content.
		app.Size(windowWidth, 60),
		app.Decorated(false), // no title bar or border
		app.TopMost(true),    // always stay above other windows
	)

	// GOROUTINES: "go someFunction()" starts the function running at the
	// same time as the rest of the program, in a goroutine (a very
	// lightweight thread). Here we use an anonymous function, written in
	// place with "func() { ... }" and called immediately with "()" at the end.
	//
	// Why? On some operating systems (macOS especially) the GUI MUST be
	// driven from the program's main thread, which is why app.Main() below
	// takes over the main thread. Our own event loop therefore runs in a
	// separate goroutine.
	go func() {
		if err := run(w, meter); err != nil {
			log.Fatal(err)
		}
		os.Exit(0) // the window was closed normally: end the program
	}()

	// Hand the main thread to Gio. app.Main never returns; the program ends
	// when os.Exit is called above.
	app.Main()
}

// run is the event loop: it waits for something to happen to the window
// and reacts to it, over and over, until the window is closed.
func run(w *app.Window, m *Meter) error {
	u := newUI(w, m)

	// Start the hover watcher in its own goroutine (see watchHover in
	// ui.go). make(chan struct{}) creates the channel we use to stop it.
	// "defer close(stop)" closes that channel when run returns, whatever the
	// reason, which tells the watcher to finish.
	stop := make(chan struct{})
	defer close(stop)
	go u.watchHover(stop)

	// ops collects the drawing operations of one frame. We declare it once
	// and reuse it for every frame, so Go doesn't have to allocate fresh
	// memory for each frame.
	var ops op.Ops

	// "for { ... }" with nothing after "for" loops forever. We leave it with
	// "return" when the window is destroyed.
	for {
		// w.Event() waits until something happens, then returns it.
		//
		// A "type switch" checks which concrete type the event has. Inside
		// each case, e has that type, so we can use its fields and methods.
		switch e := w.Event().(type) {

		case app.DestroyEvent:
			// The window was closed. e.Err is nil for a normal close, or
			// describes what went wrong.
			return e.Err

		case app.FrameEvent:
			// The window needs to be (re)drawn. NewContext resets ops and
			// bundles everything the drawing code needs into a Context.
			gtx := app.NewContext(&ops, e)
			u.frame(gtx)
			// Send the finished drawing operations to the screen.
			e.Frame(gtx.Ops)

		case app.ViewEvent:
			// Gio tells us about the native window (on Windows: its handle).
			// The hover detector needs it to ask where the window is.
			u.hover.handleViewEvent(e)
		}
	}
}
