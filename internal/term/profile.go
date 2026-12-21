package term

import (
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"path"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/term/screen"
)

// Profile is a terminal type: a character terminal (class stream), a
// block display or a printer. Only a stream profile draws and decodes
// keys; a block or printer profile has no terminfo, so Has is false,
// Capability finds nothing, its writer has no capability (Text writes
// the text as is, every other drawing operation returns
// screen.ErrUnsupported) and its decoder knows no key. Code that wants a
// character terminal asks LookupStream.
type Profile interface {
	// Info is the registry metadata (name, summary, specifications).
	Info() plugin.Info
	// Names are the TERM values this profile answers, canonical first.
	Names() []string
	// Device is the class and, for a block terminal, a printer or a
	// stream terminal with a block mode, the block facts.
	Device() Device
	Has(f screen.Feature) bool
	// Capability returns a string capability by terminfo name, decoded
	// but not yet parameterized.
	Capability(name string) (string, bool)
	NewWriter(w io.Writer, cols, rows int) screen.Writer
	NewDecoder() *Decoder
	Identity() Identity
}

// Identity is how a terminal identifies itself.
type Identity struct {
	// Query asks the terminal (DA, or ESC Z on a VT52); empty if none.
	Query string
	// Reply matches the expected answer.
	Reply *regexp.Regexp
}

// Device is what a terminal type is: its class and block facts.
type Device = plugin.TerminalMeta

// Block are a terminal type's block facts (family, model, screens).
type Block = plugin.BlockMeta

// Profiles is the terminal type registry.
var Profiles = plugin.NewRegistry[Profile]("terminal")

var (
	aliasMu sync.RWMutex
	aliases = map[string]string{}
)

// Register adds a profile under its canonical name and its aliases.
func Register(p Profile) {
	Profiles.Register(p.Info(), p)
	aliasMu.Lock()
	defer aliasMu.Unlock()
	for _, n := range p.Names() {
		aliases[strings.ToLower(n)] = p.Info().Name
	}
}

// Lookup finds the profile for a TERM value the client sent: an exact
// name or alias first (case-insensitive), then shorter forms with the
// last "-suffix" removed ("xterm-kitty" falls back to "xterm"). exact
// reports whether the first step matched. The fallback only lands on a
// stream profile: a block or printer type is found by its exact name
// alone (IBM-3279-2-X is not IBM-3279-2). A type turned off in Settings
// is not found.
func Lookup(name string) (p Profile, exact bool) {
	aliasMu.RLock()
	defer aliasMu.RUnlock()
	n := strings.ToLower(strings.TrimSpace(name))
	for first := true; n != ""; first = false {
		if canon, ok := aliases[n]; ok {
			p, _, _ := Profiles.Lookup(canon)
			if first || p == nil || p.Device().Stream() {
				return p, first
			}
			return nil, false
		}
		i := strings.LastIndexByte(n, '-')
		if i <= 0 {
			break
		}
		n = n[:i]
	}
	return nil, false
}

// LookupStream is Lookup for code that needs a character terminal (the
// menu, the shell's editor, character-mode forms): nil for a block or
// printer type, as for an unknown one.
func LookupStream(name string) (p Profile, exact bool) {
	p, exact = Lookup(name)
	if p == nil || !p.Device().Stream() {
		return nil, false
	}
	return p, exact
}

// StreamNames are the character terminal types, turned off ones left
// out, sorted.
func StreamNames() []string {
	var out []string
	for _, n := range Profiles.Names() {
		if p, _, err := Profiles.Lookup(n); err == nil && p.Device().Stream() {
			out = append(out, n)
		}
	}
	return out
}

// BlockProfiles are the block displays of a family, turned off ones
// left out, by name.
func BlockProfiles(f plugin.BlockFamily) []Profile {
	var out []Profile
	for _, n := range Profiles.Names() {
		if p, _, err := Profiles.Lookup(n); err == nil && p.Device().Display(f) {
			out = append(out, p)
		}
	}
	return out
}

// IBMNamed reports whether a TERM value follows IBM's naming of
// terminal types ("IBM-" then type and model, RFC 1576, RFC 1205),
// known here or not: RFC 2877 answers an unknown IBM printer type with
// "device not valid" rather than taking it for a character terminal.
func IBMNamed(name string) bool {
	return len(name) > 4 && strings.EqualFold(name[:4], "IBM-")
}

//go:embed res/profiles/*.ti res/profiles/profiles.json res/profiles/ibm.json res/data/keys.json res/data/da1.json
var resources embed.FS

// meta is one profile's entry in profiles.json.
type meta struct {
	Specs    []plugin.Spec   `json:"specs"`
	Maturity plugin.Maturity `json:"maturity"`
	// Family is the heading the admin UI lists it under
	// (plugin.TerminalFamilies); required.
	Family plugin.Family `json:"family"`
	// Block is the block mode of a stream terminal that has one: only
	// {"family": "hp"} (format mode and page block mode).
	Block    *plugin.BlockMeta `json:"block"`
	UTF8     bool              `json:"utf8"`
	Identity *identityJSON     `json:"identity"`
	Extra    map[string]string `json:"extra"`
	// Note says what a partial entry leaves out; it ends the summary.
	Note string `json:"note"`
}

type identityJSON struct {
	Query string `json:"query"`
	Reply string `json:"reply"`
}

var keyNames map[string]string

func init() {
	if err := loadEmbedded(); err != nil {
		panic("term: " + err.Error())
	}
	plugin.AddLister(Profiles)
}

func loadEmbedded() error {
	raw, err := resources.ReadFile("res/data/keys.json")
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, &keyNames); err != nil {
		return fmt.Errorf("data/keys.json: %w", err)
	}
	delete(keyNames, "_comment")
	profiles, err := LoadProfiles(resources, "res/profiles")
	if err != nil {
		return err
	}
	for _, p := range profiles {
		Register(p)
	}
	return nil
}

// LoadProfiles reads every *.ti terminfo source in dir and the
// profiles.json next to them, then the block displays and printers of
// ibm.json when dir has one. Every entry must have metadata, and every
// metadata key an entry.
func LoadProfiles(fsys fs.FS, dir string) ([]Profile, error) {
	raw, err := fs.ReadFile(fsys, path.Join(dir, "profiles.json"))
	if err != nil {
		return nil, err
	}
	var metas map[string]json.RawMessage
	if err := json.Unmarshal(raw, &metas); err != nil {
		return nil, fmt.Errorf("profiles.json: %w", err)
	}
	delete(metas, "_comment")
	files, err := fs.Glob(fsys, path.Join(dir, "*.ti"))
	if err != nil {
		return nil, err
	}
	var out []Profile
	seen := map[string]bool{}
	for _, f := range files {
		src, err := fs.ReadFile(fsys, f)
		if err != nil {
			return nil, err
		}
		entries, err := ParseSource(src)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		for _, e := range entries {
			name := e.Names[0]
			mraw, ok := metas[name]
			if !ok {
				return nil, fmt.Errorf("%s: %s has no entry in profiles.json", f, name)
			}
			var m meta
			dec := json.NewDecoder(strings.NewReader(string(mraw)))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&m); err != nil {
				return nil, fmt.Errorf("profiles.json: %s: %w", name, err)
			}
			p, err := newCapProfile(e, m)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", name, err)
			}
			seen[name] = true
			out = append(out, p)
		}
	}
	for name := range metas {
		if !seen[name] {
			return nil, fmt.Errorf("profiles.json: %s has no terminfo entry", name)
		}
	}
	blocks, err := loadBlockProfiles(fsys, path.Join(dir, "ibm.json"))
	if err != nil {
		return nil, err
	}
	for _, p := range blocks {
		if seen[p.info.Name] {
			return nil, fmt.Errorf("ibm.json: %s is also a terminfo entry", p.info.Name)
		}
		seen[p.info.Name] = true
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Info().Name < out[j].Info().Name })
	return out, nil
}

// capProfile is a profile described by a terminfo entry.
type capProfile struct {
	entry    *Entry
	info     plugin.Info
	device   Device
	utf8     bool
	identity Identity
	strs     map[string]string
	features map[screen.Feature]bool
	keys     map[string]string
}

func newCapProfile(e *Entry, m meta) (*capProfile, error) {
	if e.Bool("hc") || e.Bool("gn") {
		return nil, fmt.Errorf("hard-copy and generic entries are not terminals pipelette can draw on")
	}
	p := &capProfile{entry: e, utf8: m.UTF8, strs: map[string]string{}}
	for k, v := range e.Strings {
		p.strs[k] = v
	}
	for k, v := range m.Extra {
		u, err := Unescape(v)
		if err != nil {
			return nil, fmt.Errorf("extra %s: %w", k, err)
		}
		p.strs[k] = u
	}
	summary := e.Description
	if summary == "" {
		summary = e.Names[0]
	}
	if m.Note != "" {
		summary += " (" + m.Note + ")"
	}
	if m.Family == "" {
		return nil, fmt.Errorf("no family in profiles.json")
	}
	p.device = Device{Class: plugin.ClassStream, Block: m.Block}
	p.info = plugin.Info{Name: e.Names[0], Summary: summary, Specs: m.Specs, Maturity: m.Maturity, Family: m.Family, Terminal: &p.device}
	if len(e.Names) > 1 {
		p.info.Aliases = append([]string(nil), e.Names[1:]...)
	}
	if m.Identity != nil {
		q, err := Unescape(m.Identity.Query)
		if err != nil {
			return nil, fmt.Errorf("identity query: %w", err)
		}
		re, err := regexp.Compile(m.Identity.Reply)
		if err != nil {
			return nil, fmt.Errorf("identity reply: %w", err)
		}
		p.identity = Identity{Query: q, Reply: re}
	}
	p.features = p.computeFeatures()
	for _, f := range screen.Features {
		if p.features[f] {
			p.info.Features = append(p.info.Features, string(f))
		}
	}
	if err := p.info.Validate(); err != nil {
		return nil, err
	}
	p.keys = p.computeKeys()
	return p, nil
}

func (p *capProfile) has(names ...string) bool {
	for _, n := range names {
		if _, ok := p.strs[n]; !ok {
			return false
		}
	}
	return true
}

func (p *capProfile) computeFeatures() map[screen.Feature]bool {
	colors := p.entry.Number("colors")
	f := map[screen.Feature]bool{
		screen.FeatureColor8:      colors >= 8 && p.has("setaf"),
		screen.FeatureColor16:     colors >= 16 && p.has("setaf"),
		screen.FeatureColor256:    colors >= 256 && p.has("setaf"),
		screen.FeatureTrueColor:   p.has("setrgbf", "setrgbb"),
		screen.FeatureBold:        p.has("bold"),
		screen.FeatureUnderline:   p.has("smul"),
		screen.FeatureBlink:       p.has("blink"),
		screen.FeatureReverse:     p.has("rev"),
		screen.FeatureDim:         p.has("dim"),
		screen.FeatureItalic:      p.has("sitm"),
		screen.FeatureLineDrawing: p.has("acsc", "smacs", "rmacs"),
		screen.FeatureLineSize:    p.has("XDHLT", "XDHLB", "XDWL", "XSWL"),
		screen.FeatureScrollRgn:   p.has("csr"),
		screen.FeatureInsDel:      p.has("il1", "dl1"),
		screen.FeatureUTF8:        p.utf8,
		screen.FeatureAlign:       p.has("XALN"),
		screen.FeatureNational:    p.has("XG0UK", "XG0US"),
		screen.FeatureLabels:      p.has("pln", "smln"),
	}
	return f
}

// computeKeys maps every key sequence to its capability name. When the
// cursor keys are given in application mode (ESC O x), the normal mode
// form (ESC [ x) is added: the terminal sends one or the other depending
// on DECCKM (VT100 User Guide, "Cursor Key Mode").
func (p *capProfile) computeKeys() map[string]string {
	keys := map[string]string{}
	// In name order, so two capabilities with one sequence always give
	// the same name.
	names := make([]string, 0, len(p.entry.Strings))
	for name := range p.entry.Strings {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		seq := p.entry.Strings[name]
		if _, ok := keyNames[name]; !ok || seq == "" {
			continue
		}
		if _, dup := keys[seq]; !dup {
			keys[seq] = name
		}
	}
	for _, name := range []string{"kcuu1", "kcud1", "kcuf1", "kcub1", "khome", "kend"} {
		seq := p.entry.Strings[name]
		if len(seq) == 3 && seq[0] == 0x1b && seq[1] == 'O' {
			alt := "\x1b[" + seq[2:]
			if _, dup := keys[alt]; !dup {
				keys[alt] = name
			}
		}
	}
	return keys
}

func (p *capProfile) Info() plugin.Info                  { return p.info }
func (p *capProfile) Names() []string                    { return p.entry.Names }
func (p *capProfile) Device() Device                     { return p.device }
func (p *capProfile) Has(f screen.Feature) bool          { return p.features[f] }
func (p *capProfile) Identity() Identity                 { return p.identity }
func (p *capProfile) NewDecoder() *Decoder               { return newDecoder(p.keys) }
func (p *capProfile) Entry() *Entry                      { return p.entry }
func (p *capProfile) Capability(n string) (string, bool) { v, ok := p.strs[n]; return v, ok }

// KeyName is the display name of a terminfo key capability.
func KeyName(capability string) string {
	if n, ok := keyNames[capability]; ok {
		return n
	}
	return capability
}
