package gid

import (
	"bytes"
	"strings"
	"testing"
)

func TestValueAlignsContinuationLines(t *testing.T) {
	var buf bytes.Buffer
	r := newRenderer(&buf)
	r.value(10, "first\nsecond\n\nfourth")
	want := "first\n          second\n\n          fourth\n"
	if got := buf.String(); got != want {
		t.Errorf("value = %q, want %q", got, want)
	}
}

func TestValueWrapsToTerminalWidth(t *testing.T) {
	var buf bytes.Buffer
	r := newRenderer(&buf)
	r.width = 20
	r.value(10, "abcdefghijklmnop")
	want := "abcdefghij\n          klmnop\n"
	if got := buf.String(); got != want {
		t.Errorf("wrapped value = %q, want %q", got, want)
	}
}

func TestValueDoesNotWrapWithoutWidth(t *testing.T) {
	var buf bytes.Buffer
	r := newRenderer(&buf)
	r.value(10, "abcdefghijklmnop")
	want := "abcdefghijklmnop\n"
	if got := buf.String(); got != want {
		t.Errorf("unwrapped value = %q, want %q", got, want)
	}
}

func TestFieldsAlignsLabelsAndContinuations(t *testing.T) {
	var buf bytes.Buffer
	r := newRenderer(&buf)
	r.fields(2, 4, "Ab", "x", "C", "", "Multi", "one\ntwo")
	want := "  Ab    x\n" +
		"  C     Not set\n" +
		"  Multi  one\n" +
		"        two\n"
	if got := buf.String(); got != want {
		t.Errorf("fields = %q, want %q", got, want)
	}
}

func TestResultCodes(t *testing.T) {
	cases := []struct {
		kind string
		want int
	}{
		{"PASS", 0},
		{"WARN", 3},
		{"FAIL", 1},
	}
	for _, tc := range cases {
		var buf bytes.Buffer
		r := newRenderer(&buf)
		if got := r.result(tc.kind, "Label", "message"); got != tc.want {
			t.Errorf("result(%s) = %d, want %d", tc.kind, got, tc.want)
		}
		if !strings.Contains(buf.String(), tc.kind) || !strings.Contains(buf.String(), "Label") {
			t.Errorf("result(%s) output = %q", tc.kind, buf.String())
		}
	}
}

func TestShortPath(t *testing.T) {
	t.Setenv("HOME", "/home/user")
	cases := map[string]string{
		"/home/user":          "~",
		"/home/user/project":  "~/project",
		"/home/user2/project": "/home/user2/project",
		"/other/place":        "/other/place",
	}
	for path, want := range cases {
		if got := shortPath(path); got != want {
			t.Errorf("shortPath(%q) = %q, want %q", path, got, want)
		}
	}
	t.Setenv("HOME", "")
	if got := shortPath("/x/y"); got != "/x/y" {
		t.Errorf("shortPath without HOME = %q", got)
	}
}

func TestColorOnlyOnTerminalAndWithoutNoColor(t *testing.T) {
	var buf bytes.Buffer
	if newRenderer(&buf).st.Enabled {
		t.Error("buffer writer must not enable color")
	}
	t.Setenv("NO_COLOR", "1")
	if newRenderer(&buf).st.Enabled {
		t.Error("NO_COLOR must disable color")
	}
}
