package text

import "strings"

// WrapCells splits s into lines no wider than maxCells terminal display cells.
// It never drops or reorders runes: a wide rune that would overflow moves to
// the next line when the current line already has content. maxCells < 1 (or a
// string that already fits) returns s as a single line.
func WrapCells(s string, maxCells int) []string {
	if maxCells < 1 || StringCellWidth(s) <= maxCells {
		return []string{s}
	}
	lines := make([]string, 0, len(s)/maxCells+1)
	var line strings.Builder
	width := 0
	for _, r := range s {
		rw := RuneCellWidth(r)
		if width > 0 && width+rw > maxCells {
			lines = append(lines, line.String())
			line.Reset()
			width = 0
		}
		line.WriteRune(r)
		width += rw
	}
	if line.Len() > 0 || len(lines) == 0 {
		lines = append(lines, line.String())
	}
	return lines
}
