package text

import "testing"

func TestRuneCellWidth(t *testing.T) {
	cases := map[rune]int{
		0:        0,
		'a':      1,
		'界':      2,
		'😀':      2,
		'\u0301': 0, // combining accent
		'\n':     0,
	}
	for r, want := range cases {
		if got := RuneCellWidth(r); got != want {
			t.Errorf("RuneCellWidth(%q) = %d, want %d", r, got, want)
		}
	}
}

func TestStringCellWidth(t *testing.T) {
	cases := map[string]int{
		"":    0,
		"abc": 3,
		"日本語": 6,
		"a日b": 4,
	}
	for s, want := range cases {
		if got := StringCellWidth(s); got != want {
			t.Errorf("StringCellWidth(%q) = %d, want %d", s, got, want)
		}
	}
}

func TestTruncateCells(t *testing.T) {
	cases := []struct {
		in   string
		max  int
		want string
	}{
		{"abcdef", 6, "abcdef"},
		{"abcdef", 4, "abc…"},
		{"abcdef", 1, "…"},
		{"abcdef", 0, ""},
		{"日本語", 3, "日…"},
	}
	for _, tc := range cases {
		if got := TruncateCells(tc.in, tc.max); got != tc.want {
			t.Errorf("TruncateCells(%q,%d) = %q, want %q", tc.in, tc.max, got, tc.want)
		}
	}
}

func TestPadCells(t *testing.T) {
	cases := []struct {
		in    string
		width int
		right bool
		want  string
	}{
		{"abc", 5, false, "abc  "},
		{"abc", 5, true, "  abc"},
		{"abcdef", 4, false, "abc…"},
	}
	for _, tc := range cases {
		if got := PadCells(tc.in, tc.width, tc.right); got != tc.want {
			t.Errorf("PadCells(%q,%d,%v) = %q, want %q", tc.in, tc.width, tc.right, got, tc.want)
		}
	}
}

func TestPadStartCells(t *testing.T) {
	if got := PadStartCells("abc", 5); got != "abc  " {
		t.Errorf("PadStartCells = %q", got)
	}
	// Overflow spills rather than truncating identity.
	if got := PadStartCells("abcdef", 5); got != "abcdef" {
		t.Errorf("PadStartCells overflow = %q", got)
	}
}

func TestUTF8SequenceLen(t *testing.T) {
	cases := map[byte]int{
		0x41: 1, // ASCII
		0xC3: 2, // 2-byte leader
		0xE2: 3, // 3-byte leader
		0xF0: 4, // 4-byte leader
		0x80: 1, // stray continuation
		0xFF: 1, // invalid
	}
	for first, want := range cases {
		if got := UTF8SequenceLen(first); got != want {
			t.Errorf("UTF8SequenceLen(%#x) = %d, want %d", first, got, want)
		}
	}
}
