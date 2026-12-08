// This file is only compiled on Windows. Two things tell Go that:
//
//  1. The "_windows" at the end of the file name. Go treats file names
//     ending in _windows.go, _linux.go, _darwin.go (macOS), etc. specially:
//     they are only built for that operating system.
//  2. The "//go:build windows" line below, called a build constraint. It says
//     the same thing explicitly. Either one alone would be enough; having
//     both makes the intent obvious to a reader.
//
// The other half of this pair is hover_other.go, which provides the same
// functions for every other operating system. Both files define a type
// called hoverDetector with the same methods, so the rest of the program
// can use it without caring which operating system it runs on.

//go:build windows

package main

import (
	"sync/atomic" // values that several goroutines can share safely
	"syscall"     // low-level access to the operating system
	"unsafe"      // lets us hand Go memory to Windows; use with great care

	"gioui.org/app"
)

// Why do we need this file at all?
//
// When the mouse is over the window, we show the interface list and the
// × buttons. Most GUI toolkits tell you when the mouse leaves a window, but
// our whole background is marked as a "drag to move the window" area (see
// ui.go), and on Windows the mouse events over such an area go straight to
// the operating system instead of to Gio. So we ask Windows directly, a few
// times per second: "where is the mouse cursor, and where is our window?"
// (The asking is done by watchHover in ui.go.)

// Windows exposes its functions through DLL files (shared libraries).
// GetCursorPos and GetWindowRect live in user32.dll.
//
// "var ( ... )" declares several package-level variables at once. They are
// created once, when the program starts. "Lazy" means the DLL is not actually
// loaded until the first time we call one of its functions.
var (
	user32            = syscall.NewLazyDLL("user32.dll")
	procGetCursorPos  = user32.NewProc("GetCursorPos")
	procGetWindowRect = user32.NewProc("GetWindowRect")
)

// point and rect mirror the POINT and RECT structures from the Windows API
// documentation, field for field. Windows writes directly into their memory,
// so the field types and order must match exactly (int32 = Windows "LONG").
type point struct {
	X, Y int32
}

type rect struct {
	Left, Top, Right, Bottom int32
}

// hoverDetector answers one question: is the mouse cursor over our window?
type hoverDetector struct {
	// hwnd is the Windows "window handle": a number that identifies our
	// window to the operating system. It stays 0 until Gio tells us the
	// real value (see handleViewEvent).
	//
	// It is an atomic.Uintptr rather than a plain uintptr because TWO
	// goroutines use it at the same time: the event loop writes it, and the
	// hover watcher (watchHover in ui.go) reads it. If two goroutines touch
	// the same ordinary variable at once and one of them writes, that is a
	// "data race": the reader might see a half-written value. Atomic types
	// make every read (Load) and write (Store) happen in one indivisible step.
	// (Try "go build -race" to build a program that detects data races.)
	hwnd atomic.Uintptr
}

// handleViewEvent is called by the event loop in main.go for every
// app.ViewEvent. Gio sends one when the native window has been created,
// carrying its handle.
func (h *hoverDetector) handleViewEvent(e app.ViewEvent) {
	// app.ViewEvent is an INTERFACE: a value that could hold any of several
	// concrete types (one per operating system). A "type assertion"
	// e.(app.Win32ViewEvent) asks "is it really a Win32ViewEvent?". With
	// the two-value form, ok is false instead of the program crashing when
	// the answer is no.
	if v, ok := e.(app.Win32ViewEvent); ok {
		h.hwnd.Store(v.HWND) // 0 when the window is being destroyed
	}
}

// cursorInside reports whether the mouse cursor is inside the window.
func (h *hoverDetector) cursorInside() bool {
	hwnd := h.hwnd.Load() // read the shared value once, safely
	if hwnd == 0 {
		return false // we don't know our window yet
	}

	var p point
	var r rect

	// proc.Call calls the Windows function. Every argument must be a
	// uintptr (a plain number the size of a memory address). For functions
	// that fill in a structure, we pass the structure's address:
	//   &p                 - "the address of p", a *point
	//   unsafe.Pointer(&p) - the same address, with its type erased
	//   uintptr(...)       - the address as a plain number
	// Windows then writes the answer into p. The first value Call returns
	// is the function's own result: non-zero means success for both of
	// these functions.
	ok, _, _ := procGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	if ok == 0 {
		return false
	}
	ok, _, _ = procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
	if ok == 0 {
		return false
	}

	// Both positions are in screen pixels, so a simple comparison does it.
	// (Right and Bottom are just outside the window, hence < not <=.)
	return p.X >= r.Left && p.X < r.Right && p.Y >= r.Top && p.Y < r.Bottom
}
