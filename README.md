# Net Meter (Go)

A tiny, always-on-top, frameless window that shows the current (`now`) and
highest (`max`) download ▼ and upload ▲ speed of a network interface.

This is a Go port of the Rust program in `../net_meter`, written to be read
by someone **learning Go**: almost every line is explained in comments.

## What it does

- Measures the speed of every network interface once per second.
- Shows the speed of one interface: at start, the one that has moved the most
  data.
- Move the mouse over the window and it grows to show:
  - the list of interfaces: click one to show it instead;
  - a **×** on the `now` line, which closes the program;
  - a **×** on the `max` line, which resets the maximum.
- Drag the window anywhere on its background to move it (there is no title bar).

## Building and running

You need [Go](https://go.dev/dl/) 1.22 or newer. No C compiler is needed.

```sh
# Run straight from the source code (compiles to a temporary folder first):
go run .

# Run the automated tests (add -v to see each test's name):
go test ./...

# One time, and again whenever assets/icon.ico changes: embed the icon and a
# Windows manifest into the program. This downloads and runs the go-winres
# tool, which writes rsrc_windows_*.syso files that "go build" picks up.
go generate

# Build a real .exe. -H=windowsgui hides the black console window, like
# windows_subsystem = "windows" in the Rust version. -s -w make it smaller.
go build -ldflags "-H=windowsgui -s -w" -o netmeter_go.exe .
```

Run `go generate` before building the .exe you plan to keep. Without it the
program still works, but it has no icon. The manifest also makes the whole
program DPI-aware, which keeps the hover detection exact on screens scaled
above 100 %.

## Files, in a good reading order

| File               | What it teaches                                                         |
|--------------------|-------------------------------------------------------------------------|
| `meter.go`         | packages, imports, structs, maps, methods, errors, `switch`, `fmt`      |
| `meter_test.go`    | Go's built-in testing, table-driven tests                               |
| `main.go`          | `main`, goroutines, the event loop, type switches, `go:generate`        |
| `ui.go`            | the Gio GUI library: immediate mode, layouts, closures, `defer`         |
| `hover_windows.go` | build constraints, calling Windows DLLs, pointers and `unsafe`          |
| `hover_other.go`   | the non-Windows twin of the file above                                  |
| `go.mod`, `go.sum` | the module name and the exact versions of the libraries used            |
| `assets/`          | the icon, and `make_icon.py` that draws it (copied from the Rust project) |

## Libraries used

- [Gio](https://gioui.org) (`gioui.org`): the GUI. Like egui in the Rust
  version, it is *immediate mode*: the whole window is described again in
  every frame.
- [gopsutil](https://github.com/shirou/gopsutil) (`github.com/shirou/gopsutil/v4/net`):
  reads the byte counters of each network interface, like `sysinfo` in Rust.
- [go-winres](https://github.com/tc-hib/go-winres): only during `go generate`,
  to embed the icon. It is not part of the finished program.

## Rust → Go cheat sheet

How the ideas of the original program look in Go:

| Rust                                    | Go                                                         |
|-----------------------------------------|------------------------------------------------------------|
| `Cargo.toml`                            | `go.mod` (+ `go.sum` for checksums)                        |
| `cargo run` / `cargo build --release`   | `go run .` / `go build .`                                  |
| `struct Rate { down: f64, up: f64 }`    | `type Rate struct { Down, Up float64 }`                    |
| `#[derive(Default)]`                    | automatic: every type has a zero value                     |
| `pub` / private                         | Capitalised name = exported, lower case = private          |
| `impl NetMeter { fn sample(&mut self) }`| `func (m *Meter) Sample()` (a method with a pointer receiver) |
| `HashMap<String, Rate>`                 | `map[string]Rate`                                          |
| `Vec<String>`                           | `[]string` (a slice)                                       |
| `Option<T>` / `.unwrap_or_default()`    | the "comma ok" form `v, ok := m[k]`, or just `m[k]` (zero if missing) |
| `Result<T, E>` and `?`                  | return `(T, error)` and `if err != nil { return ..., err }` |
| `a.saturating_sub(b)`                   | written by hand: `saturatingSub` in `meter.go`             |
| `format!("{:6.1}", x)`                  | `fmt.Sprintf("%6.1f", x)`                                  |
| closures `\|ui\| { ... }`               | function literals `func(gtx layout.Context) layout.Dimensions { ... }` |
| `#[cfg(windows)]`                       | `//go:build windows` or a `_windows.go` file name          |
| `build.rs` + `winresource`              | `//go:generate` + `go-winres` (run by hand)                |
| `#![windows_subsystem = "windows"]`     | `go build -ldflags -H=windowsgui`                          |
| `cargo test`                            | `go test ./...`                                            |

## Differences from the Rust version

- **Window size.** The Rust version adds up fixed row heights. The Go version
  measures the content it has just drawn and sizes the window to fit it, so
  there are no magic numbers to keep in sync.
- **Hover detection.** egui tells the program when the mouse leaves. Here the
  background is a "drag to move" area, and Windows does not pass mouse
  movement over such an area to the program. So `hover_windows.go` asks
  Windows for the cursor and window positions 10 times per second.
- **Tooltips.** The × buttons have no "Close" / "Reset max" tooltip, because
  Gio has no built-in tooltips. The button on the `now` line closes; the one
  on the `max` line resets.
- **Other operating systems.** The code is written to work on Linux and macOS
  too (see `hover_other.go`). There the interface list and × buttons are always
  shown, because the hover detection is Windows-only. Note that on those
  systems Gio needs a C compiler and some system libraries to build; see
  <https://gioui.org/doc/install>. This port has only been tried on Windows.
