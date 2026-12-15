package tn5250

import (
	"strings"
	"testing"

	"github.com/nebuloss/pipelette/internal/proto/telnet/scs"
)

// The job file renders, within its page, its commands understood.
func TestJobRenders(t *testing.T) {
	b, err := renderJob(map[string]string{"JOB": "7", "DEVICE": "PRT0001"})
	if err != nil {
		t.Fatal(err)
	}
	text, err := scs.Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	pages := strings.Split(text, "\f")
	if len(pages) != 2 {
		t.Fatalf("%d pages:\n%s", len(pages), text)
	}
	for _, l := range strings.Split(pages[0], "\n") {
		if len(l) > 80 {
			t.Errorf("line wider than the page: %q", l)
		}
	}
	if !strings.Contains(text, "TEST JOB 7") || !strings.Contains(text, "Printer PRT0001") {
		t.Errorf("variables not replaced:\n%s", text)
	}
}

func TestIsPrinter(t *testing.T) {
	for _, c := range []struct {
		term string
		env  map[string]string
		want bool
	}{
		{"IBM-3812-1", nil, true},
		{"ibm-5553-b01", nil, true},
		{"IBM-3477-FC", map[string]string{"IBMFONT": "12"}, false}, // a display
		{"IBM-4214-2", map[string]string{"IBMFONT": "12"}, true},   // refused: 8903
		{"IBM-4214-2", map[string]string{"DEVNAME": "P1"}, false},
		{"XTERM", map[string]string{"IBMFONT": "12"}, false},
	} {
		if got := isPrinter(c.term, c.env); got != c.want {
			t.Errorf("%s %v: %v", c.term, c.env, got)
		}
	}
}
