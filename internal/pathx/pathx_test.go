package pathx

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExpandHome(t *testing.T) {
	cases := []struct{ in, home, want string }{
		{"~/x", "/home/u", "/home/u/x"},
		{"~", "/home/u", "/home/u"},
		{"~/", "/home/u", "/home/u"},
		{"~x", "/home/u", "~x"},
		{"/a", "/home/u", "/a"},
		{"~/x", "", "~/x"},
	}
	for _, tc := range cases {
		if got := ExpandHome(tc.in, tc.home); got != tc.want {
			t.Errorf("ExpandHome(%q, %q) = %q, want %q", tc.in, tc.home, got, tc.want)
		}
	}
}

func TestResolveExisting(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	real := filepath.Join(base, "real")
	if err := os.MkdirAll(filepath.Join(real, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}

	cases := []struct{ name, in, want string }{
		{"existing", real, real},
		{"symlinked prefix", filepath.Join(link, "sub", "new"), filepath.Join(real, "sub", "new")},
		{"missing suffix", filepath.Join(real, "a", "b"), filepath.Join(real, "a", "b")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ResolveExisting(tc.in)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("ResolveExisting(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}

	t.Run("broken symlink errors", func(t *testing.T) {
		broken := filepath.Join(base, "broken")
		if err := os.Symlink(filepath.Join(base, "missing"), broken); err != nil {
			t.Fatal(err)
		}
		if _, err := ResolveExisting(filepath.Join(broken, "x")); err == nil {
			t.Fatal("expected an error through a broken symlink")
		}
	})
}
