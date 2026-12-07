// Package style is Keen's minimal ANSI styling layer. It centralizes the
// escape sequences and the single capability decision (terminal + NO_COLOR)
// shared by every applet, so color behavior cannot drift between commands.
package style

import (
	"io"
	"os"

	"github.com/divijg19/Keen/internal/terminal"
)

// ANSI sequences matching Fish's set_color output for the styles the original
// shell tools used.
const (
	Reset       = "\x1b[m"
	BoldCyan    = "\x1b[36;1m"
	BoldGreen   = "\x1b[32;1m"
	BoldRed     = "\x1b[31;1m"
	BoldYellow  = "\x1b[33;1m"
	Dim         = "\x1b[2m"
	BrightBlack = "\x1b[90m"
)

// Style applies ANSI sequences only when enabled.
type Style struct {
	Enabled bool
}

// For returns the styling capability of w. Color is used only when w is a
// terminal and NO_COLOR is absent (its presence disables color regardless of
// value).
func For(w io.Writer) Style {
	if _, set := os.LookupEnv("NO_COLOR"); set {
		return Style{}
	}
	return Style{Enabled: terminal.IsTerminalWriter(w)}
}

// Apply wraps text in code when styling is enabled; otherwise it returns text
// unchanged.
func (s Style) Apply(code, text string) string {
	if !s.Enabled {
		return text
	}
	return code + text + Reset
}

// Paint writes code to w when styling is enabled. Errors are discarded: these
// are the process's own output streams.
func (s Style) Paint(w io.Writer, code string) {
	if s.Enabled {
		_, _ = io.WriteString(w, code)
	}
}

// Normal writes the reset sequence when styling is enabled.
func (s Style) Normal(w io.Writer) {
	if s.Enabled {
		_, _ = io.WriteString(w, Reset)
	}
}
