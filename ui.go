// This file draws the window and reacts to clicks. It uses Gio
// (https://gioui.org), a GUI library written entirely in Go.
//
// HOW GIO WORKS (read this first!)
//
// Gio is an "immediate mode" GUI, like egui in the Rust version. There are
// no long-lived button or label objects sitting in a window. Instead, every
// time the window needs to be drawn (a "frame"), our code runs from top to
// bottom and describes the whole window again: "a label here, a button
// there". If the data changed, the next frame simply describes something
// different. This makes the code read like a plain recipe.
//
// Each frame:
//  1. we check what happened since the last frame (was a button clicked?),
//  2. we update our data accordingly,
//  3. we describe the window from scratch.
//
// The few things that must survive between frames (which button is being
// pressed, for example) are kept in small state objects such as
// widget.Clickable, which we store in our ui struct.
//
// Gio vocabulary used below:
//   - layout.Context (usually called gtx): passed to every drawing function.
//     It carries the list of drawing operations being built (gtx.Ops), the
//     size limits for the current piece (gtx.Constraints), the screen
//     density (gtx.Metric) and the input events.
//   - layout.Dimensions: what a drawing function returns: the size it took.
//   - layout.Widget: any function of the form
//     func(gtx layout.Context) layout.Dimensions.
//     Labels, buttons, spacers and whole rows are all just widgets.
//   - unit.Dp ("density-independent pixel") is a size that looks the same on
//     every screen; Gio converts it to real pixels with gtx.Dp(...).
//     unit.Sp is the same idea for font sizes.
package main

import (
	"image"       // integer points and rectangles, in real pixels
	"image/color" // colours
	"math"        // math.Ceil, to round up
	"time"

	"gioui.org/app"
	"gioui.org/font/gofont" // the Go fonts, bundled inside the program
	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

// Sizes. A const block can give its constants a type, here unit.Dp / unit.Sp.
const (
	windowWidth unit.Dp = 330 // fixed width of the window
	padding     unit.Dp = 6   // empty space around the content
	gap         unit.Dp = 8   // horizontal space between the pieces of a line
	textSize    unit.Sp = 16  // font size of all text

	// How often watchHover checks whether the mouse entered or left the
	// window. Checking is cheap (no drawing), so it can be frequent.
	hoverPoll = 100 * time.Millisecond
)

// Colours. color.NRGBA has four 0–255 values: Red, Green, Blue, and Alpha
// (opacity: 255 is fully opaque). These match the Rust version and egui's
// default dark theme.
//
// Go cannot declare struct values as const, so these are variables. Nothing
// changes them; the lower-case names keep them private to this package.
var (
	downColor      = color.NRGBA{R: 60, G: 170, B: 90, A: 255}   // green ▼
	upColor        = color.NRGBA{R: 210, G: 90, B: 60, A: 255}   // orange-red ▲
	backgroundCol  = color.NRGBA{R: 27, G: 27, B: 27, A: 255}    // window
	textCol        = color.NRGBA{R: 200, G: 200, B: 200, A: 255} // normal text
	weakTextCol    = color.NRGBA{R: 110, G: 110, B: 110, A: 255} // "now"/"max"
	hoverCol       = color.NRGBA{R: 60, G: 60, B: 60, A: 255}    // under the mouse
	selectedCol    = color.NRGBA{R: 0, G: 92, B: 128, A: 255}    // chosen interface
	separatorColor = color.NRGBA{R: 60, G: 60, B: 60, A: 255}    // dividing line
)

// ui holds everything the user interface needs between frames.
type ui struct {
	window *app.Window
	theme  *material.Theme // fonts and default colours for labels
	meter  *Meter          // the measurements to display (see meter.go)
	hover  hoverDetector   // is the mouse over the window? (hover_*.go)

	// State of the two × buttons. widget.Clickable remembers presses,
	// hovering and clicks between frames.
	closeButton widget.Clickable
	resetButton widget.Clickable

	// One Clickable per interface name in the list. We store POINTERS
	// (*widget.Clickable): a Clickable must stay at the same place in
	// memory between frames, and map values get copied around.
	interfaceButtons map[string]*widget.Clickable

	// The window height we last asked for, so that we only ask again when
	// it actually changes (asking every frame would be wasteful).
	currentHeight unit.Dp
}

// newUI prepares the user interface for a window and a meter.
func newUI(w *app.Window, m *Meter) *ui {
	theme := material.NewTheme()
	// The "shaper" turns text into shapes on screen. We give it the Go
	// fonts (including the monospace "Go Mono"). The fonts installed on the
	// computer stay available too, as a fallback for characters the Go fonts
	// lack, such as ▼ and ▲.
	theme.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()))
	theme.Palette.Fg = textCol
	theme.Palette.Bg = backgroundCol

	return &ui{
		window:           w,
		theme:            theme,
		meter:            m,
		interfaceButtons: make(map[string]*widget.Clickable),
	}
}

// frame is called by the event loop in main.go each time the window must be
// drawn. This is the heart of the user interface.
func (u *ui) frame(gtx layout.Context) {
	// Refresh the speeds (does nothing if less than a second has passed).
	u.meter.Sample()
	hovered := u.hover.cursorInside()
	names := u.meter.Interfaces()

	// --- Step 1: react to clicks from the previous frame. ---------------
	// In Gio you ask a Clickable "were you clicked?" BEFORE drawing it.
	// Clicked returns true once per click.
	if u.closeButton.Clicked(gtx) {
		// Ask the window to close. The event loop will then receive an
		// app.DestroyEvent and the program ends.
		u.window.Perform(system.ActionClose)
	}
	if u.resetButton.Clicked(gtx) {
		u.meter.ResetPeak()
	}
	for _, name := range names {
		if u.buttonFor(name).Clicked(gtx) {
			u.meter.Select(name)
		}
	}

	// --- Step 2: paint the background. ---------------------------------
	// paint.Fill covers the whole current area with one colour.
	paint.Fill(gtx.Ops, backgroundCol)

	// Mark the whole window as a "move" area: pressing the mouse button on
	// it and dragging moves the window, as dragging a title bar would. We
	// need this because the window has no title bar (it is "undecorated").
	//
	// clip.Rect{...}.Push(...) starts an area, and Pop() ends it. Everything
	// added in between applies to that area only. Buttons drawn LATER, on
	// top, take precedence, so they stay clickable.
	area := clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops)
	system.ActionInputOp(system.ActionMove).Add(gtx.Ops)
	area.Pop()

	// --- Step 3: draw the content and measure its height. ---------------
	// We make a copy of gtx with an almost unlimited height, so the content
	// can tell us how tall it really wants to be, even when the window is
	// currently too small. Anything outside the window is simply cut off.
	// (gtx is a struct, so "content := gtx" copies it; changing content's
	// constraints leaves gtx untouched.)
	content := gtx
	content.Constraints.Min = image.Point{} // no minimum size
	content.Constraints.Max.Y = 1 << 20     // about a million pixels

	dims := layout.UniformInset(padding).Layout(content, func(gtx layout.Context) layout.Dimensions {
		return u.layoutContent(gtx, hovered, names)
	})

	// --- Step 4: resize the window to fit the content. -------------------
	// The window grows to show the interface list while the mouse is over
	// it, and shrinks back afterwards. dims.Size.Y is in real pixels;
	// dividing by PxPerDp converts it to Dp, which is what the window
	// option wants. math.Ceil rounds up so the content is never cut off.
	wantHeight := unit.Dp(math.Ceil(float64(float32(dims.Size.Y) / gtx.Metric.PxPerDp)))
	if wantHeight != u.currentHeight {
		u.currentHeight = wantHeight
		u.window.Option(
			app.Size(windowWidth, wantHeight),
			// Equal minimum and maximum sizes stop the user from resizing
			// the window by dragging its edges, like the Rust version.
			app.MinSize(windowWidth, wantHeight),
			app.MaxSize(windowWidth, wantHeight),
		)
	}

	// --- Step 5: ask to be drawn again when new numbers are due. ---------
	// Gio only redraws when something happens (a click, the mouse moving
	// over a button...). We also want fresh numbers when the mouse is still,
	// so we ask for the next frame at the moment the next sample is due:
	// once per second. Redrawing more often would show the same numbers
	// again and waste processor time.
	gtx.Execute(op.InvalidateCmd{At: u.meter.NextSample()})
}

// watchHover runs in its own goroutine (started by run in main.go). Ten
// times per second it checks whether the mouse is over the window, and
// asks for a redraw only when that CHANGES: when the mouse arrives (to show
// the list) or leaves (to hide it). Checking costs almost nothing; drawing
// is what is expensive, so this keeps the program light.
//
// stop is a CHANNEL: a pipe that goroutines use to talk to each other. The
// type "<-chan struct{}" means "a channel we can only receive from, which
// carries empty values". Nobody ever sends on it; when run returns, it
// CLOSES the channel, and receiving from a closed channel succeeds at once.
// That is the standard Go way of saying "stop now" to a goroutine.
func (u *ui) watchHover(stop <-chan struct{}) {
	// A Ticker delivers the current time on its channel C at a fixed
	// interval. "defer ticker.Stop()" releases it when we return.
	ticker := time.NewTicker(hoverPoll)
	defer ticker.Stop()

	last := u.hover.cursorInside()
	for {
		// select waits until ONE of its channels has something, then runs
		// that case. Here: either we are told to stop, or the ticker ticks.
		select {
		case <-stop:
			return
		case <-ticker.C:
			now := u.hover.cursorInside()
			if now != last {
				last = now
				// Invalidate asks Gio for a new frame. It is one of the few
				// window methods that is safe to call from another goroutine.
				u.window.Invalidate()
			}
		}
	}
}

// layoutContent draws the two lines of speeds and, while hovered, the list
// of interfaces below them.
func (u *ui) layoutContent(gtx layout.Context, hovered bool, names []string) layout.Dimensions {
	// A Flex arranges its children in a row or a column. Each child is
	// either Rigid (takes exactly the size it needs) or Flexed (shares
	// whatever space is left over).
	//
	// We build the list of children step by step in a slice, because how
	// many there are depends on whether the mouse is over the window.
	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return u.speedLine(gtx, "now", u.meter.Current(), &u.closeButton, hovered)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return u.speedLine(gtx, "max", u.meter.Peak(), &u.resetButton, hovered)
		}),
	}

	if hovered {
		children = append(children, layout.Rigid(separator))
		for _, name := range names {
			// Closures (functions defined inside other functions) can use
			// the variables around them; here, name. Since Go 1.22 each
			// loop iteration gets its own copy of name, so each row
			// remembers the right one.
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return u.interfaceRow(gtx, name)
			}))
		}
	}

	// "children..." spreads the slice out into separate arguments, because
	// Flex.Layout accepts any number of FlexChild values.
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

// speedLine draws one line such as:
//
//	now ▼  12.3 kB/s  ▲   1.4 kB/s        ×
//
// The × button only appears while the mouse is over the window.
func (u *ui) speedLine(gtx layout.Context, label string, r Rate, button *widget.Clickable, showButton bool) layout.Dimensions {
	children := []layout.FlexChild{
		layout.Rigid(u.text(label, weakTextCol)),
		layout.Rigid(layout.Spacer{Width: gap}.Layout),
		layout.Rigid(u.text("▼"+formatRate(r.Down), downColor)),
		layout.Rigid(layout.Spacer{Width: gap}.Layout),
		layout.Rigid(u.text("▲"+formatRate(r.Up), upColor)),
		// This empty Flexed child soaks up the remaining width, which pushes
		// the button (added next) to the right edge.
		layout.Flexed(1, layout.Spacer{}.Layout),
	}
	if showButton {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return u.smallButton(gtx, button, "×")
		}))
	}
	// Alignment: layout.Middle centres the children vertically in the row.
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, children...)
}

// text returns a widget that draws s in the given colour, in a monospace
// font (every character equally wide, so the numbers stay lined up).
//
// Notice the return type, layout.Widget: text does not draw anything
// itself. It builds and returns a FUNCTION that will draw when called.
// That is handy for Flex, which wants widgets it can call when it decides
// where they go.
func (u *ui) text(s string, c color.NRGBA) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		l := material.Label(u.theme, textSize, s)
		l.Color = c
		// "Go Mono" is the monospace font that comes with Gio. Characters
		// it lacks, such as ▼ and ▲, are taken from the system's fonts.
		l.Font.Typeface = "Go Mono"
		l.MaxLines = 1
		return l.Layout(gtx)
	}
}

// smallButton draws a compact button: a symbol with a grey background
// while the mouse is over it.
func (u *ui) smallButton(gtx layout.Context, button *widget.Clickable, symbol string) layout.Dimensions {
	// button.Layout makes the area of whatever we draw inside it clickable.
	return button.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		bg := backgroundCol
		if button.Hovered() {
			bg = hoverCol
		}
		return background(gtx, bg, func(gtx layout.Context) layout.Dimensions {
			return layout.UniformInset(unit.Dp(2)).Layout(gtx, u.text(symbol, textCol))
		})
	})
}

// interfaceRow draws one selectable line of the interface list. The chosen
// interface is highlighted, like a selected item in a list box.
func (u *ui) interfaceRow(gtx layout.Context, name string) layout.Dimensions {
	button := u.buttonFor(name)
	return button.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		bg := backgroundCol
		switch {
		case name == u.meter.Selected():
			bg = selectedCol
		case button.Hovered():
			bg = hoverCol
		}
		// Make the row as wide as the window, so the highlight is too.
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return background(gtx, bg, func(gtx layout.Context) layout.Dimensions {
			inset := layout.Inset{Top: 2, Bottom: 2, Left: 4, Right: 4}
			return inset.Layout(gtx, u.text(name, textCol))
		})
	})
}

// buttonFor returns the Clickable of an interface row, creating it the
// first time a name is seen.
func (u *ui) buttonFor(name string) *widget.Clickable {
	b, ok := u.interfaceButtons[name]
	if !ok {
		// new(T) allocates a zero-valued T and returns a pointer to it.
		b = new(widget.Clickable)
		u.interfaceButtons[name] = b
	}
	return b
}

// background draws content on top of a rectangle with slightly rounded
// corners, filled with col. The rectangle is exactly the size of content.
//
// It is a plain function, not a method: it needs nothing from ui.
func background(gtx layout.Context, col color.NRGBA, content layout.Widget) layout.Dimensions {
	// layout.Background lays out content first, then draws the first widget
	// behind it at the same size (passed to it as gtx.Constraints.Min).
	return layout.Background{}.Layout(gtx,
		func(gtx layout.Context) layout.Dimensions {
			size := gtx.Constraints.Min
			// "defer" runs a call when the surrounding function returns.
			// Here: limit painting to a rounded rectangle, and remove that
			// limit again on the way out. Push returns the "undo" handle,
			// and we defer calling its Pop method.
			defer clip.UniformRRect(image.Rectangle{Max: size}, gtx.Dp(3)).Push(gtx.Ops).Pop()
			paint.Fill(gtx.Ops, col)
			return layout.Dimensions{Size: size}
		},
		content,
	)
}

// separator draws a thin horizontal line across the full width, with a
// little space above and below it.
//
// Its signature matches layout.Widget exactly, so we can pass the function
// itself (separator, without parentheses) wherever a widget is expected.
func separator(gtx layout.Context) layout.Dimensions {
	return layout.Inset{Top: 4, Bottom: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		size := image.Pt(gtx.Constraints.Max.X, gtx.Dp(1))
		defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
		paint.Fill(gtx.Ops, separatorColor)
		return layout.Dimensions{Size: size}
	})
}
