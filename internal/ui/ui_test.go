package ui

import (
	"bytes"
	"strings"
	"testing"
)

func TestProgressBarPlainAndColor(t *testing.T) {
	var out, errBuf bytes.Buffer
	plain := &UI{Out: &out, Err: &errBuf, Color: false, Interactive: false}
	got := plain.ProgressBar(0.5, 10)
	if got != "[#####-----]  50%" {
		t.Errorf("plain ProgressBar(0.5, 10) = %q", got)
	}

	colored := &UI{Out: &out, Err: &errBuf, Color: true, Interactive: true}
	gotColor := colored.ProgressBar(1.0, 10)
	if !strings.Contains(gotColor, "██████████") || !strings.Contains(gotColor, "100%") {
		t.Errorf("colored ProgressBar(1.0, 10) = %q", gotColor)
	}
}

func TestNoColorDisablesANSI(t *testing.T) {
	var out, errBuf bytes.Buffer
	u := New(&out, &errBuf, true)
	if u.Color {
		t.Errorf("expected Color == false when noColor=true")
	}
	if u.Green("hello") != "hello" {
		t.Errorf("expected plain text when Color is disabled")
	}
}
