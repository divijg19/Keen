package env

import (
	"reflect"
	"testing"
)

func TestFilter(t *testing.T) {
	in := []string{"A=1", "B=2", "C=3", "B=override"}
	cases := []struct {
		name  string
		names []string
		want  []string
	}{
		{"none", nil, in},
		{"one", []string{"B"}, []string{"A=1", "C=3"}},
		{"several", []string{"A", "C"}, []string{"B=2", "B=override"}},
		{"absent", []string{"Z"}, in},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Filter(in, tc.names...); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Filter = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestLookup(t *testing.T) {
	environ := []string{"A=1", "B=2", "A=override"}
	cases := []struct {
		name    string
		environ []string
		key     string
		want    string
	}{
		{"last duplicate wins", environ, "A", "override"},
		{"single", environ, "B", "2"},
		{"absent", environ, "Z", ""},
		{"no equals sign", []string{"BROKEN", "A=1"}, "BROKEN", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Lookup(tc.environ, tc.key); got != tc.want {
				t.Errorf("Lookup(%v, %q) = %q, want %q", tc.environ, tc.key, got, tc.want)
			}
		})
	}

	t.Run("nil uses the process environment", func(t *testing.T) {
		t.Setenv("GID_TEST_LOOKUP", "process")
		if got := Lookup(nil, "GID_TEST_LOOKUP"); got != "process" {
			t.Errorf("Lookup(nil) = %q, want process", got)
		}
	})
}
