package term

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/term/screen"
)

// Every terminal type says its class; the IBM ones have their family,
// heading, TERM and screens (GA23-0059 for the 3270 models).
func TestBlockEntries(t *testing.T) {
	count := map[plugin.TerminalClass]map[plugin.BlockFamily]int{plugin.ClassBlock: {}, plugin.ClassPrinter: {}}
	for _, i := range Profiles.Infos() {
		if i.Terminal == nil {
			t.Errorf("%s: no class in the catalog", i.Name)
			continue
		}
		p, _, _ := Profiles.Lookup(i.Name)
		d := p.Device()
		if err := d.Validate(); err != nil {
			t.Errorf("%s: %v", i.Name, err)
		}
		if d.Stream() {
			continue
		}
		b := d.Block
		count[d.Class][b.Family]++
		if want := map[plugin.BlockFamily]plugin.Family{plugin.Block3270: plugin.FamilyIBM3270, plugin.Block5250: plugin.FamilyIBM5250}[b.Family]; i.Family != want {
			t.Errorf("%s: heading %q, want %q", i.Name, i.Family, want)
		}
		if strings.ToLower(b.Term) != i.Name || len(i.Specs) == 0 || len(p.Names()) != 1 {
			t.Errorf("%s: TERM %q, specs %v, names %v", i.Name, b.Term, i.Specs, p.Names())
		}
		if d.Class == plugin.ClassBlock && (b.Rows != 24 || b.Cols != 80) {
			t.Errorf("%s: default screen %dx%d", i.Name, b.Rows, b.Cols)
		}
	}
	want := map[plugin.TerminalClass]map[plugin.BlockFamily]int{
		plugin.ClassBlock:   {plugin.Block3270: 17, plugin.Block5250: 18},
		plugin.ClassPrinter: {plugin.Block3270: 1, plugin.Block5250: 2},
	}
	for c, fs := range want {
		for f, n := range fs {
			if count[c][f] != n {
				t.Errorf("%s %s: %d types, want %d", f, c, count[c][f], n)
			}
		}
	}
}

func TestBlockScreens(t *testing.T) {
	for name, want := range map[string]struct {
		rows, cols               int
		color, extended, dynamic bool
	}{
		"IBM-3278-2":   {24, 80, false, false, false},
		"IBM-3278-2-E": {24, 80, false, true, false},
		"IBM-3278-3":   {32, 80, false, false, false},
		"IBM-3279-4-E": {43, 80, true, true, false},
		"IBM-3279-5":   {27, 132, true, false, false},
		"IBM-DYNAMIC":  {24, 80, false, false, true},
		"IBM-3477-FC":  {27, 132, true, false, false},
		"IBM-3180-2":   {27, 132, false, false, false},
		"IBM-5251-11":  {24, 80, false, false, false},
		"IBM-5555-C01": {24, 80, true, false, false},
	} {
		p, exact := Lookup(name)
		if p == nil || !exact || p.Device().Class != plugin.ClassBlock {
			t.Errorf("%s: %v exact=%v", name, p, exact)
			continue
		}
		b := p.Device().Block
		r, c := b.Alternate()
		if r != want.rows || c != want.cols || b.Color != want.color || b.Extended != want.extended || b.Dynamic != want.dynamic {
			t.Errorf("%s: %+v", name, b)
		}
	}
	for _, name := range []string{"IBM-3287-1", "IBM-3812-1", "ibm-5553-b01"} {
		if p, _ := Lookup(name); p == nil || p.Device().Class != plugin.ClassPrinter {
			t.Errorf("%s: not a printer", name)
		}
	}
}

// A block type is found by its exact name, in any case, and never by
// suffix stripping; a stream consumer sees none.
func TestBlockLookup(t *testing.T) {
	for in, want := range map[string]string{"IBM-3279-2-E": "ibm-3279-2-e", "ibm-3279-2-e": "ibm-3279-2-e", "IBM-3279-2": "ibm-3279-2", " IBM-DYNAMIC ": "ibm-dynamic"} {
		if p, exact := Lookup(in); p == nil || !exact || p.Info().Name != want {
			t.Errorf("Lookup(%q) = %v %v", in, p, exact)
		}
	}
	for _, in := range []string{"IBM-3279-2-X", "IBM-3279-6", "IBM-3477-FC-1", "IBM-4214-2"} {
		if p, _ := Lookup(in); p != nil {
			t.Errorf("Lookup(%q) = %s", in, p.Info().Name)
		}
	}
	for _, in := range []string{"IBM-3278-2", "IBM-3812-1", "IBM-3477-FC"} {
		if p, _ := LookupStream(in); p != nil {
			t.Errorf("LookupStream(%q) = %s", in, p.Info().Name)
		}
	}
	if p, exact := LookupStream("xterm-kitty"); p == nil || exact || p.Info().Name != "xterm" {
		t.Errorf("LookupStream(xterm-kitty) = %v %v", p, exact)
	}
	for _, n := range StreamNames() {
		if strings.HasPrefix(n, "ibm-") {
			t.Errorf("StreamNames has %s", n)
		}
	}
	if got := len(BlockProfiles(plugin.Block3270)); got != 17 {
		t.Errorf("3270 displays: %d", got)
	}
	for in, want := range map[string]bool{"IBM-4214-2": true, "ibm-3179-2": true, "IBM-": false, "xterm": false, "ibm3151": false} {
		if IBMNamed(in) != want {
			t.Errorf("IBMNamed(%q) = %v", in, !want)
		}
	}
}

// hp2392 is a stream terminal with the HP block mode.
func TestHPBlockFamily(t *testing.T) {
	for _, n := range []string{"hp2392", "hp70092"} {
		d := mustLookup(t, n).Device()
		if !d.Stream() || d.Block == nil || d.Block.Family != plugin.BlockHP {
			t.Errorf("%s: %+v", n, d)
		}
	}
	if d := mustLookup(t, "vt220").Device(); !d.Stream() || d.Block != nil {
		t.Errorf("vt220: %+v", d)
	}
}

// A block profile draws nothing: no capability, no feature, no key.
func TestBlockProfileInert(t *testing.T) {
	p := mustLookup(t, "IBM-3279-2-E")
	if p.Has(screen.FeatureColor8) || len(p.Info().Features) != 0 {
		t.Error("a block profile has features")
	}
	if _, ok := p.Capability("cup"); ok {
		t.Error("a block profile has cup")
	}
	var out bytes.Buffer
	w := p.NewWriter(&out, 80, 24)
	if err := w.Move(1, 1); !errors.Is(err, screen.ErrUnsupported) {
		t.Errorf("Move: %v", err)
	}
	dec := p.NewDecoder()
	for _, k := range append(dec.Feed([]byte("\x1bOPa")), dec.Flush()...) {
		if k.Cap != "" {
			t.Errorf("key %+v", k)
		}
	}
}

func TestLoadBlockProfilesErrors(t *testing.T) {
	ti := "demo|demo term,\n\tcup=\\E[%i%p1%d;%p2%dH,\n"
	base := `{"demo":{"specs":[{"id":"x"}],"maturity":"stable","family":"other"}}`
	spec := `"specs":{"3270":[{"id":"GA23-0059"}]}`
	cases := map[string]string{
		"bad field":   `{` + spec + `,"types":[],"bogus":1}`,
		"lower case":  `{` + spec + `,"types":[{"term":"ibm-x","class":"block","summary":"x","block":{"family":"3270","rows":24,"cols":80}}]}`,
		"no screen":   `{` + spec + `,"types":[{"term":"IBM-X","class":"block","summary":"x","block":{"family":"3270"}}]}`,
		"bad family":  `{` + spec + `,"types":[{"term":"IBM-X","class":"block","summary":"x","block":{"family":"hp","rows":24,"cols":80}}]}`,
		"no spec":     `{"types":[{"term":"IBM-X","class":"block","summary":"x","block":{"family":"5250","rows":24,"cols":80}}]}`,
		"bad class":   `{` + spec + `,"types":[{"term":"IBM-X","class":"tty","summary":"x","block":{"family":"3270","rows":24,"cols":80}}]}`,
		"printer row": `{` + spec + `,"types":[{"term":"IBM-X","class":"printer","summary":"x","block":{"family":"3270","rows":24}}]}`,
		"terminfo":    `{` + spec + `,"types":[{"term":"DEMO","class":"block","summary":"x","block":{"family":"3270","rows":24,"cols":80}}]}`,
	}
	for name, ibm := range cases {
		fsys := fstest.MapFS{"d/demo.ti": {Data: []byte(ti)}, "d/profiles.json": {Data: []byte(base)}, "d/ibm.json": {Data: []byte(ibm)}}
		if _, err := LoadProfiles(fsys, "d"); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	ok := fstest.MapFS{"d/demo.ti": {Data: []byte(ti)}, "d/profiles.json": {Data: []byte(base)},
		"d/ibm.json": {Data: []byte(`{` + spec + `,"types":[{"term":"IBM-X","class":"block","summary":"x","block":{"family":"3270","rows":24,"cols":80}}]}`)}}
	ps, err := LoadProfiles(ok, "d")
	if err != nil || len(ps) != 2 || ps[1].Info().Name != "ibm-x" || ps[1].Device().Block.Term != "IBM-X" {
		t.Errorf("valid: %v %v", ps, err)
	}
}
