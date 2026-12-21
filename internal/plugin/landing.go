package plugin

import (
	"errors"
	"fmt"
	"strings"
)

// Device is what an application sees of the terminal (docs/ARCHITECTURE.md):
// a byte stream with a terminal driver, records read and written through
// termio, or a form terminal.
type Device string

const (
	// DeviceStream: bytes through the line discipline. Every protocol with
	// a session carries it.
	DeviceStream Device = "stream"
	// DeviceRecord: line reads and writes (termio). Natively on a protocol
	// whose terminal edits lines itself, else emulated by the server on
	// the stream.
	DeviceRecord Device = "record"
	// DeviceForm: a block-mode form terminal (form.Terminal). Natively on
	// a protocol that carries one, else emulated by the server on the
	// stream (character-mode forms).
	DeviceForm Device = "form"
)

func (d Device) valid() bool {
	switch d {
	case DeviceStream, DeviceRecord, DeviceForm:
		return true
	}
	return false
}

// LandingGroup is a family of applications, as the admin UI lists them
// under a heading. The set is fixed: a new backend joins one of these.
type LandingGroup string

const (
	// GroupShell: command interpreters, a prompt and commands (POSIX
	// shell, MPE CI).
	GroupShell LandingGroup = "shell"
	// GroupFullScreen: screens drawn with the terminal's own sequences
	// (the test menu).
	GroupFullScreen LandingGroup = "full-screen"
	// GroupForms: applications of fields filled in and sent with one key
	// (3270, 5250, HP block mode, character-mode forms).
	GroupForms LandingGroup = "forms"
	// GroupDiagnostic: tools that show the bytes themselves (echo, hex
	// dump).
	GroupDiagnostic LandingGroup = "diagnostic"
)

// GroupInfo is a group with its heading, for the admin UI.
type GroupInfo struct {
	ID      LandingGroup `json:"id"`
	Title   string       `json:"title"`
	Summary string       `json:"summary"`
}

// LandingGroups are the groups in the order the admin UI shows them: what
// people land in most first, the diagnostics last.
var LandingGroups = []GroupInfo{
	{GroupShell, "Command interpreters", "a prompt and commands, as on the host imitated"},
	{GroupFullScreen, "Full-screen applications", "screens drawn with the terminal's own sequences"},
	{GroupForms, "Forms", "fields filled in and sent with one key, as on block-mode terminals"},
	{GroupDiagnostic, "Diagnostics", "the bytes themselves, for testing the client"},
}

func (g LandingGroup) valid() bool {
	for _, i := range LandingGroups {
		if i.ID == g {
			return true
		}
	}
	return false
}

// Landing says, for a backend, what a session lands in: how the admin UI
// names it, what it imitates and what it needs of the terminal.
type Landing struct {
	// Title names it as a choice: "MPE/iX command interpreter".
	Title string `json:"title"`
	// Phrase ends "lands in ...": "the MPE interpreter".
	Phrase string       `json:"phrase"`
	Group  LandingGroup `json:"group"`
	// Emulates is the host or system imitated: "Unix (POSIX)", "HP 3000
	// MPE/iX"; empty for a test tool that imitates none.
	Emulates string `json:"emulates,omitempty"`
	// Device is the terminal device the application uses.
	Device Device `json:"device"`
	// Logon is empty when the session signs in through the protocol's
	// authentication or the getty-style prompt; else a short name of the
	// backend's own dialog ("MPE HELLO"): it implements plugin.Greeter.
	Logon string `json:"logon,omitempty"`
	// Terms are the terminal types it suits, best first (term.Profiles
	// names); empty: any.
	Terms []string `json:"terms,omitempty"`
}

// Validate checks a landing is complete.
func (l Landing) Validate() error {
	if strings.TrimSpace(l.Title) == "" {
		return errors.New("landing without a title")
	}
	if strings.TrimSpace(l.Phrase) == "" {
		return errors.New("landing without a phrase")
	}
	if !l.Group.valid() {
		return fmt.Errorf("landing: unknown group %q", l.Group)
	}
	if !l.Device.valid() {
		return fmt.Errorf("landing: unknown device %q", l.Device)
	}
	for _, t := range l.Terms {
		if !nameRE.MatchString(t) {
			return fmt.Errorf("landing: invalid terminal type %q", t)
		}
	}
	return nil
}

// validateKinds checks the fields that belong to one kind of extension.
func (i Info) validateKinds() error {
	if i.Landing != nil {
		if err := i.Landing.Validate(); err != nil {
			return err
		}
	}
	if i.Server != nil {
		if err := i.Server.Validate(); err != nil {
			return err
		}
	}
	if i.Terminal != nil {
		if err := i.Terminal.Validate(); err != nil {
			return err
		}
	}
	if i.Family != "" {
		if err := ValidateFamily(i.Family); err != nil {
			return err
		}
	}
	for _, d := range i.Native {
		// The stream goes without saying: every protocol with a session
		// carries it.
		if d == DeviceStream || !d.valid() {
			return fmt.Errorf("native device %q: record or form", d)
		}
	}
	return nil
}

// Carries reports whether a protocol carries a device natively: the
// stream always, the others when it lists them.
func (i Info) Carries(d Device) bool {
	if d == DeviceStream {
		return true
	}
	for _, n := range i.Native {
		if n == d {
			return true
		}
	}
	return false
}

// requireLanding is the backends' own check: every backend says what it
// lands in.
func requireLanding(i Info) error {
	if i.Landing == nil {
		return errors.New("backend without a landing")
	}
	return nil
}

func init() {
	Backends.require = requireLanding
}
