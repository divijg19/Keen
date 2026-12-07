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
