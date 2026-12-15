package plugin

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestLandingValidate(t *testing.T) {
	ok := Landing{Title: "MPE/iX command interpreter", Phrase: "the MPE interpreter", Group: GroupShell,
		Emulates: "HP 3000 MPE/iX", Device: DeviceRecord, Logon: "MPE HELLO", Terms: []string{"hp2392"}}
	if err := ok.Validate(); err != nil {
		t.Fatalf("valid landing refused: %v", err)
	}
	bad := map[string]func(l *Landing){
		"no title":  func(l *Landing) { l.Title = " " },
		"no phrase": func(l *Landing) { l.Phrase = "" },
		"group":     func(l *Landing) { l.Group = "games" },
		"no group":  func(l *Landing) { l.Group = "" },
		"device":    func(l *Landing) { l.Device = "block" },
		"no device": func(l *Landing) { l.Device = "" },
		"term":      func(l *Landing) { l.Terms = []string{"HP 2392"} },
	}
	for name, f := range bad {
		l := ok
		f(&l)
		if l.Validate() == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestLandingGroups(t *testing.T) {
	seen := map[LandingGroup]bool{}
	for _, g := range LandingGroups {
		if seen[g.ID] || g.Title == "" || g.Summary == "" {
			t.Errorf("group %+v: duplicate or incomplete", g)
		}
		seen[g.ID] = true
	}
	for _, g := range []LandingGroup{GroupShell, GroupFullScreen, GroupForms, GroupDiagnostic} {
		if !seen[g] {
			t.Errorf("group %q not listed", g)
		}
	}
}

func TestNative(t *testing.T) {
	base := Info{Name: "p", Summary: "P", Reference: "x", Maturity: Stable}
	i := base
	i.Native = []Device{DeviceRecord}
	if err := i.Validate(); err != nil {
		t.Errorf("record: %v", err)
	}
	if !i.Carries(DeviceStream) || !i.Carries(DeviceRecord) || i.Carries(DeviceForm) {
		t.Errorf("Carries wrong for %v", i.Native)
	}
	for _, d := range []Device{DeviceStream, "block"} {
		i.Native = []Device{d}
		if i.Validate() == nil {
			t.Errorf("native %q accepted", d)
		}
	}
}

// The backends' registry refuses a backend without a landing; other
// registries do not ask for one.
func TestBackendsRequireLanding(t *testing.T) {
	info := Info{Name: "x", Summary: "X", Reference: "x", Maturity: Stable}
	if err := Backends.Check(info); err == nil || !strings.Contains(err.Error(), "landing") {
		t.Errorf("backend without landing: %v", err)
	}
	if err := Transports.Check(info); err != nil {
		t.Errorf("transport: %v", err)
	}
	info.Landing = &Landing{Title: "X", Phrase: "x", Group: GroupDiagnostic, Device: DeviceStream}
	if err := Backends.Check(info); err != nil {
		t.Errorf("backend with landing: %v", err)
	}
	info.Landing.Group = "nope"
	if err := Backends.Check(info); err == nil {
		t.Error("invalid landing accepted")
	}
}

// The JSON the admin UI reads.
func TestLandingJSON(t *testing.T) {
	b, err := json.Marshal(Info{Name: "echo", Landing: &Landing{Title: "Echo", Phrase: "echo", Group: GroupDiagnostic, Device: DeviceStream}})
	if err != nil {
		t.Fatal(err)
	}
	want := `"landing":{"title":"Echo","phrase":"echo","group":"diagnostic","device":"stream"}`
	if !strings.Contains(string(b), want) {
		t.Errorf("JSON %s, want %s", b, want)
	}
}

func TestTerminalFamilies(t *testing.T) {
	seen := map[Family]bool{}
	for _, f := range TerminalFamilies {
		if seen[f.ID] || f.Title == "" || f.Summary == "" {
			t.Errorf("family %+v: duplicate or incomplete", f)
		}
		seen[f.ID] = true
	}
	if last := TerminalFamilies[len(TerminalFamilies)-1].ID; last != FamilyOther {
		t.Errorf("last family %q, want other", last)
	}
	base := Info{Name: "t", Summary: "T", Reference: "x", Maturity: Stable}
	i := base
	i.Family = FamilyHP
	if err := i.Validate(); err != nil {
		t.Errorf("hp: %v", err)
	}
	i.Family = "acme"
	if i.Validate() == nil {
		t.Error("unknown family accepted")
	}
}
