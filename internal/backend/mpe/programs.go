package mpe

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/nebuloss/pipelette/internal/termio"
)

// The test programs, run with RUN (or by name alone, an implied RUN).
// They are pipelette's, not HP's: their names follow MPE's rules so a
// terminal emulator's scripts can start them as they would a program in
// PUB.SYS.

// program is a test program.
type program struct {
	name string
	run  func(c *ci, parm int) error
}

var programs = map[string]*program{}

func init() {
	for _, p := range []*program{
		{name: "TESTCC", run: (*ci).testCC},
		{name: "TESTREAD", run: (*ci).testRead},
	} {
		programs[p.name] = p
	}
}

// findProgram finds a program by name, alone or qualified with PUB.SYS.
func findProgram(name string) *program {
	n := strings.ToUpper(strings.TrimSpace(name))
	if base, rest, ok := strings.Cut(n, "."); ok {
		if rest != "PUB" && rest != "PUB.SYS" {
			return nil
		}
		n = base
	}
	return programs[n]
}

func programNames() []string {
	var out []string
	for n := range programs {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// write writes a record of a program; a break suspends the program.
func (c *ci) write(data string, cc termio.CarriageControl) error {
	if c.broke() {
		if err := c.breakMode(); err != nil {
			return err
		}
	}
	return c.s.WriteRecord([]byte(data), cc)
}

// testCC shows every family of carriage-control code of FWRITE's table
// (Intrinsics Reference Manual, table 4-10), each line saying what the
// terminal should have done.
func (c *ci) testCC(parm int) error {
	type rec struct {
		text string
		cc   termio.CarriageControl
	}
	steps := []rec{
		{"", termio.Page | termio.Pre},
		{msg("testcc.page"), termio.Single},
		{msg("testcc.single"), termio.Single},
		{msg("testcc.double"), termio.Double},
		{msg("testcc.after-double"), termio.Single},
		{msg("testcc.triple"), termio.Triple},
		{msg("testcc.after-triple"), termio.Single},
		{msg("testcc.skip0"), termio.Skip(0)},
		{msg("testcc.skip0-over"), termio.Single},
		{msg("testcc.nospace"), termio.NoSpace},
		{msg("testcc.nospace-over"), termio.Single},
		{msg("testcc.skip2"), termio.Skip(2)},
		{msg("testcc.after-skip2"), termio.Single},
		{msg("testcc.prompt"), termio.Prompt},
		{"[A]", termio.Prompt},
		{"[B]", termio.Prompt},
		{"[C]", termio.Single},
		{msg("testcc.pre-double"), termio.Double | termio.Pre},
		{msg("testcc.pre-skip3"), termio.Skip(3) | termio.Pre},
		// Prespace leaves the cursor after the text: an empty record
		// with prespace returns to a fresh line.
		{"", termio.Single | termio.Pre},
		{msg("testcc.zero"), termio.CarriageControl(0)},
		{msg("testcc.other"), termio.CarriageControl(0o104)},
		{msg("testcc.end"), termio.Single},
	}
	for _, r := range steps {
		if err := c.write(r.text, r.cc); err != nil {
			return err
		}
	}
	return nil
}

// readTest is one of TESTREAD's reads.
type readTest struct {
	key string
	o   termio.ReadOpts
}

var readTests = []readTest{
	{"timed", termio.ReadOpts{Max: 80, Echo: true, Edited: true, Timeout: 10 * time.Second}},
	{"noecho", termio.ReadOpts{Max: 80, Edited: true}},
	{"binary", termio.ReadOpts{Max: 8, Binary: true, Timeout: 60 * time.Second}},
	{"terminator", termio.ReadOpts{Max: 80, Echo: true, Edited: true, Terminator: ';'}},
	{"count", termio.ReadOpts{Max: 5, Echo: true, Edited: true}},
	{"unedited", termio.ReadOpts{Max: 80, Echo: true}},
}

// testRead runs the read tests (PARM=n: the n-th only), showing what
// each read returned and how it ended.
func (c *ci) testRead(parm int) error {
	tests := readTests
	if parm >= 1 && parm <= len(readTests) {
		tests = readTests[parm-1 : parm]
	}
	if err := c.write(msg("testread.title"), termio.Single); err != nil {
		return err
	}
	for i, t := range tests {
		n := strconv.Itoa(i + 1)
		if len(tests) == 1 {
			n = strconv.Itoa(parm)
		}
		if err := c.write("", termio.Single); err != nil {
			return err
		}
		if err := c.write(msg("testread.heading", "n", n, "title", msg(t.textKey("title"))), termio.Single); err != nil {
			return err
		}
		if err := c.write(msg(t.textKey("prompt")), termio.Prompt); err != nil {
			return err
		}
		start := time.Now()
		rec, err := c.read(t.o)
		if err != nil {
			return err
		}
		if rec.Reason != termio.ReasonCR {
			// Only an end of record moves to the next line.
			if err := c.write("", termio.Single); err != nil {
				return err
			}
		}
		result := msg("testread.result", "n", strconv.Itoa(len(rec.Data)), "reason", msg(reasonKey(rec.Reason)),
			"time", fmt.Sprintf("%.1f", time.Since(start).Seconds()))
		for _, l := range []string{result, msg("testread.hex", "hex", hexBytes(rec.Data)), msg("testread.text", "text", printable(rec.Data))} {
			if err := c.write(l, termio.Single); err != nil {
				return err
			}
		}
	}
	return c.write(msg("testread.end"), termio.Single)
}

func hexBytes(b []byte) string {
	var s strings.Builder
	for i, x := range b {
		if i > 0 {
			s.WriteByte(' ')
		}
		fmt.Fprintf(&s, "%02X", x)
	}
	return s.String()
}

func printable(b []byte) string {
	out := make([]byte, len(b))
	for i, x := range b {
		if x < 0x20 || x >= 0x7f {
			x = '.'
		}
		out[i] = x
	}
	return string(out)
}

// textKey is the catalog key of one of the test's texts.
func (t readTest) textKey(what string) string { return "testread." + t.key + "." + what }

// reasonKey is the catalog key that says how a read ended.
func reasonKey(r termio.Reason) string { return "reason." + strings.ToLower(r.String()) }
