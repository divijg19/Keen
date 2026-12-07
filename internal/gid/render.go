// Package gid implements Keen's Git identity diagnostics: inspecting commit
// identity, signing configuration, remote transports, and authentication
// against the configured GitHub account. It is read-only.
package gid

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/divijg19/Keen/internal/terminal"
)

// ANSI sequences matching Fish's set_color output for the styles the original
// implementation used. Color is applied only on a terminal and only when
// NO_COLOR is unset.
const (
	styleNormal     = "\x1b[m"
	styleBoldCyan   = "\x1b[36;1m"
	styleBoldGreen  = "\x1b[32;1m"
	styleBoldRed    = "\x1b[31;1m"
	styleBoldYellow = "\x1b[33;1m"
	styleDim        = "\x1b[2m"
)

// renderer owns one output stream and the color decision for it.
type renderer struct {
	out   io.Writer
	color bool
}

func newRenderer(out io.Writer) *renderer {
	return &renderer{out: out, color: colorEnabled(out)}
}

func colorEnabled(out io.Writer) bool {
	// NO_COLOR disables color by its presence, regardless of value.
	if _, set := os.LookupEnv("NO_COLOR"); set {
		return false
	}
	return terminal.IsTerminalWriter(out)
}

// Output helpers deliberately discard I/O errors: the report streams to a
// terminal or pipe and there is no meaningful recovery from a closed stream.
func (r *renderer) print(args ...any) {
	_, _ = fmt.Fprint(r.out, args...)
}

func (r *renderer) printf(format string, args ...any) {
	_, _ = fmt.Fprintf(r.out, format, args...)
}

func (r *renderer) println(args ...any) {
	_, _ = fmt.Fprintln(r.out, args...)
}

func (r *renderer) paint(style string) {
	if r.color {
		r.print(style)
	}
}

func (r *renderer) normal() {
	if r.color {
		r.print(styleNormal)
	}
}

func (r *renderer) heading(text string) {
	r.print("  ")
	r.paint(styleBoldCyan)
	r.print(text)
	r.normal()
	r.println()
}

func (r *renderer) section(text string) {
	r.println()
	r.heading(text)
}

// value prints a value whose first line follows a label and whose continuation
// lines align under that value column. Empty continuation lines stay empty.
func (r *renderer) value(column int, text string) {
	lines := strings.Split(text, "\n")
	r.println(lines[0])
	for _, line := range lines[1:] {
		if line == "" {
			r.println()
			continue
		}
		r.printf("%*s%s\n", column, "", line)
	}
}

// fields prints label/value pairs with a fixed gutter and label width.
func (r *renderer) fields(gutter, width int, pairs ...string) {
	column := gutter + width + 2
	for i := 0; i+1 < len(pairs); i += 2 {
		label, value := pairs[i], pairs[i+1]
		if value == "" {
			value = "Not set"
		}
		r.printf("%*s", gutter, "")
		r.paint(styleDim)
		r.printf("%-*s", width, label)
		r.normal()
		r.print("  ")
		r.value(column, value)
	}
}

// result prints one PASS/WARN/FAIL line and returns its exit code
// (0 pass, 3 warning, 1 failure).
func (r *renderer) result(kind, label, message string, details ...string) int {
	code := 0
	r.print("  ")
	switch kind {
	case "PASS":
		r.paint(styleBoldGreen)
	case "WARN":
		r.paint(styleBoldYellow)
		code = 3
	case "FAIL":
		r.paint(styleBoldRed)
		code = 1
	}
	r.print(kind)
	r.normal()
	r.printf("  %-10s  ", label)
	r.value(20, message)
	for _, detail := range details {
		r.printf("%20s", "")
		r.value(20, detail)
	}
	return code
}

// shortPath contracts the user's home directory to "~" for display.
func shortPath(path string) string {
	home := os.Getenv("HOME")
	if home == "" {
		return path
	}
	if path == home {
		return "~"
	}
	prefix := home + "/"
	if strings.HasPrefix(path, prefix) {
		return "~/" + strings.TrimPrefix(path, prefix)
	}
	return path
}
