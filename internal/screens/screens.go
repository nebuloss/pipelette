// Package screens holds the test screens: each is a data file in res/screens/
// (embedded at build time) made of abstract drawing operations
// (package screen), so it draws on every terminal type. A few operations
// generate content in code (colour palettes, the line-drawing table);
// everything else, including all text, is data.
//
// Adding a screen is adding a file to defs/ (or registering a Screen
// from another package).
package screens

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"

	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/term/screen"
)

//go:embed res/screens/*.json res/text
var resources embed.FS

// Screen is one test screen.
type Screen struct {
	ID          string        `json:"id"`
	Title       string        `json:"title"`
	Description []string      `json:"description"`
	Order       int           `json:"order"`
	Requires    []string      `json:"requires"`
	Specs       []plugin.Spec `json:"specs"`
	Ops         []Op          `json:"ops"`
	// texts are the files the screen's text_file operations name.
	texts fs.FS
}

// Op is one drawing operation. Op names the operation; the other fields
// are its arguments. Negative rows count from the bottom (-1 is the
// last row), negative columns from the right.
type Op struct {
	Op   string          `json:"op"`
	Row  *int            `json:"row,omitempty"`
	Col  *int            `json:"col,omitempty"`
	Text string          `json:"text,omitempty"`
	Src  string          `json:"src,omitempty"`
	Name string          `json:"name,omitempty"`
	Set  string          `json:"set,omitempty"`
	Size string          `json:"size,omitempty"`
	Top  int             `json:"top,omitempty"`
	Bot  int             `json:"bottom,omitempty"`
	Attr *AttrSpec       `json:"attr,omitempty"`
	Args json.RawMessage `json:"args,omitempty"`
}

// AttrSpec is an attribute set in a screen file. Colours are an index
// ("fg": 1) or "#rrggbb".
type AttrSpec struct {
	Bold      bool `json:"bold,omitempty"`
	Dim       bool `json:"dim,omitempty"`
	Italic    bool `json:"italic,omitempty"`
	Underline bool `json:"underline,omitempty"`
	Blink     bool `json:"blink,omitempty"`
	Reverse   bool `json:"reverse,omitempty"`
	Invisible bool `json:"invisible,omitempty"`
	Strike    bool `json:"strike,omitempty"`
	Fg        any  `json:"fg,omitempty"`
	Bg        any  `json:"bg,omitempty"`
}

// Registry holds the screens.
var Registry = plugin.NewRegistry[*Screen]("test screen")

func init() {
	list, err := Load(resources, "res/screens", "res/text")
	if err != nil {
		panic("screens: " + err.Error())
	}
	for _, s := range list {
		Register(s)
	}
	plugin.AddLister(Registry)
}

// Register adds a screen.
func Register(s *Screen) {
	info := plugin.Info{Name: s.ID, Summary: s.Title, Specs: s.Specs, Maturity: plugin.Experimental}
	if len(s.Specs) == 0 {
		info.Reference = "built-in test screen"
	}
	Registry.Register(info, s)
}

// Sorted returns the screens in menu order.
func Sorted() []*Screen {
	var out []*Screen
	for _, n := range Registry.Names() {
		s, _, _ := Registry.Lookup(n)
		out = append(out, s)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Order != out[j].Order {
			return out[i].Order < out[j].Order
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// Load reads every screen in dir; text_file sources are read from texts.
func Load(fsys fs.FS, dir, texts string) ([]*Screen, error) {
	files, err := fs.Glob(fsys, path.Join(dir, "*.json"))
	if err != nil {
		return nil, err
	}
	sub, err := fs.Sub(fsys, texts)
	if err != nil {
		return nil, err
	}
	var out []*Screen
	for _, f := range files {
		raw, err := fs.ReadFile(fsys, f)
		if err != nil {
			return nil, err
		}
		dec := json.NewDecoder(strings.NewReader(string(raw)))
		dec.DisallowUnknownFields()
		var s Screen
		if err := dec.Decode(&s); err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		s.texts = sub
		if err := s.validate(); err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		out = append(out, &s)
	}
	return out, nil
}

var knownFeatures = func() map[string]bool {
	m := map[string]bool{}
	for _, f := range screen.Features {
		m[string(f)] = true
	}
	return m
}()

func (s *Screen) validate() error {
	if s.ID == "" || s.Title == "" {
		return errors.New("id and title are required")
	}
	for _, r := range s.Requires {
		if !knownFeatures[r] {
			return fmt.Errorf("unknown feature %q", r)
		}
	}
	for i, op := range s.Ops {
		if err := op.validate(s); err != nil {
			return fmt.Errorf("op %d (%s): %w", i, op.Op, err)
		}
	}
	return nil
}

func (op Op) validate(s *Screen) error {
	switch op.Op {
	case "clear", "clear_eol", "clear_eos", "reset", "reset_scroll_region", "scroll_up", "scroll_down",
		"insert_line", "delete_line", "insert_char", "delete_char", "save_cursor", "restore_cursor",
		"fill", "bell", "header", "move", "show_cursor", "hide_cursor":
	case "text":
		if op.Text == "" {
			return errors.New("text is empty")
		}
	case "text_file":
		if _, err := fs.Stat(s.texts, op.Src); err != nil {
			return err
		}
	case "attr":
		if op.Attr == nil {
			return errors.New("attr is missing")
		}
		if _, err := op.Attr.toAttr(); err != nil {
			return err
		}
	case "charset":
		if _, err := charset(op.Set); err != nil {
			return err
		}
	case "line_size":
		if _, err := lineSize(op.Size); err != nil {
			return err
		}
	case "scroll_region":
		if op.Top < 0 || op.Bot < op.Top {
			return errors.New("bad region")
		}
	case "generate":
		g, ok := generators[op.Name]
		if !ok {
			return fmt.Errorf("unknown generator %q", op.Name)
		}
		if g.check != nil {
			return g.check(op.Args)
		}
	default:
		return errors.New("unknown operation")
	}
	return nil
}

func charset(name string) (screen.Charset, error) {
	switch name {
	case "ascii":
		return screen.ASCII, nil
	case "line-drawing":
		return screen.LineDrawing, nil
	case "uk":
		return screen.UK, nil
	}
	return 0, fmt.Errorf("unknown character set %q", name)
}

func lineSize(name string) (screen.LineSize, error) {
	switch name {
	case "single-width":
		return screen.SingleWidth, nil
	case "double-width":
		return screen.DoubleWidth, nil
	case "double-height-top":
		return screen.DoubleHeightTop, nil
	case "double-height-bottom":
		return screen.DoubleHeightBottom, nil
	}
	return 0, fmt.Errorf("unknown line size %q", name)
}

func parseColor(v any) (screen.Color, error) {
	switch c := v.(type) {
	case nil:
		return screen.Color{}, nil
	case float64:
		if c < 0 || c > 255 || c != float64(int(c)) {
			return screen.Color{}, fmt.Errorf("colour index %v", c)
		}
		return screen.Indexed(int(c)), nil
	case string:
		var r, g, b uint8
		if _, err := fmt.Sscanf(c, "#%02x%02x%02x", &r, &g, &b); err != nil || len(c) != 7 {
			return screen.Color{}, fmt.Errorf("colour %q: use an index or #rrggbb", c)
		}
		return screen.RGB(r, g, b), nil
	}
	return screen.Color{}, fmt.Errorf("colour %v: use an index or #rrggbb", v)
}

func (a AttrSpec) toAttr() (screen.Attr, error) {
	fg, err := parseColor(a.Fg)
	if err != nil {
		return screen.Attr{}, err
	}
	bg, err := parseColor(a.Bg)
	if err != nil {
		return screen.Attr{}, err
	}
	return screen.Attr{Bold: a.Bold, Dim: a.Dim, Italic: a.Italic, Underline: a.Underline,
		Blink: a.Blink, Reverse: a.Reverse, Invisible: a.Invisible, Strike: a.Strike, Fg: fg, Bg: bg}, nil
}

// Missing returns the features the screen needs and w lacks.
func (s *Screen) Missing(w screen.Writer) []string {
	var out []string
	for _, r := range s.Requires {
		if !w.Has(screen.Feature(r)) {
			out = append(out, r)
		}
	}
	return out
}
