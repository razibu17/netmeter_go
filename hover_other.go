// This file is the non-Windows twin of hover_windows.go. The build constraint
// below reads "build this file when the target is NOT Windows" (! means not).
// Exactly one of the two files is compiled into any given program.
//
// The original Rust program is a Windows tool, and this Go port detects the
// mouse with Windows functions. On other systems we take the simple route
// and always report "hovered", so the interface list and the × buttons are
// always visible and the program stays fully usable.

//go:build !windows

package main

import "gioui.org/app"

// hoverDetector has no fields on this platform: it has nothing to remember.
// An empty struct takes up no memory at all.
type hoverDetector struct{}

// handleViewEvent ignores the event. The parameter has no name ("_") on
// purpose: we must accept it to match the Windows version, but don't use it.
func (h *hoverDetector) handleViewEvent(_ app.ViewEvent) {}

// cursorInside always says yes; see the comment at the top of the file.
func (h *hoverDetector) cursorInside() bool { return true }
