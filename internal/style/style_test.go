package style

import (
	"bytes"
	"testing"
)

func TestApply(t *testing.T) {
	on := Style{Enabled: true}
	if got := on.Apply(BoldCyan, "x"); got != BoldCyan+"x"+Reset {
		t.Errorf("enabled Apply = %q", got)
	}
	off := Style{}
	if got := off.Apply(BoldCyan, "x"); got != "x" {
		t.Errorf("disabled Apply = %q", got)
	}
}

func TestForBufferDisablesColor(t *testing.T) {
	var buf bytes.Buffer
	if For(&buf).Enabled {
		t.Error("buffer writer must not enable color")
	}
}

func TestForHonorsNoColor(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	var buf bytes.Buffer
	if For(&buf).Enabled {
		t.Error("NO_COLOR presence must disable color")
	}
}

func TestPaintAndNormal(t *testing.T) {
	var buf bytes.Buffer
	on := Style{Enabled: true}
	on.Paint(&buf, BoldRed)
	on.Normal(&buf)
	if got, want := buf.String(), BoldRed+Reset; got != want {
		t.Errorf("paint/normal = %q, want %q", got, want)
	}

	buf.Reset()
	off := Style{}
	off.Paint(&buf, BoldRed)
	off.Normal(&buf)
	if buf.Len() != 0 {
		t.Errorf("disabled style wrote %q", buf.String())
	}
}
