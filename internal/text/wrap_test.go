package text

import (
	"strings"
	"testing"
)

func TestWrapCells(t *testing.T) {
	cases := []struct {
		name string
		in   string
		max  int
		want []string
	}{
		{"empty", "", 5, []string{""}},
		{"fits exactly", "abcde", 5, []string{"abcde"}},
		{"ascii split", "abcdef", 3, []string{"abc", "def"}},
		{"cjk split", "日本語", 4, []string{"日本", "語"}},
		{"mixed", "a日b", 3, []string{"a日", "b"}},
		{"zero width rides along", "e\u0301x", 1, []string{"e\u0301", "x"}},
		{"zero budget", "abcdef", 0, []string{"abcdef"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := WrapCells(tc.in, tc.max)
			if len(got) != len(tc.want) {
				t.Fatalf("WrapCells(%q,%d) = %q, want %q", tc.in, tc.max, got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Errorf("line %d = %q, want %q", i, got[i], tc.want[i])
				}
				if tc.max > 0 && StringCellWidth(got[i]) > tc.max && len([]rune(got[i])) > 1 {
					t.Errorf("line %q exceeds %d cells", got[i], tc.max)
				}
			}
			if joined := strings.Join(got, ""); joined != tc.in {
				t.Errorf("lossless join = %q, want %q", joined, tc.in)
			}
		})
	}
}
