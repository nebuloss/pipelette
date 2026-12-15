package forms

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nebuloss/pipelette/internal/auth"
	"github.com/nebuloss/pipelette/internal/form"
	"github.com/nebuloss/pipelette/internal/plugintest"
)

// fake is a scripted form terminal: it answers each Read with the next
// reply and keeps what was shown.
type fake struct {
	caps    form.Caps
	shown   []*form.Screen
	replies []form.Reply
}

func (f *fake) Caps() form.Caps { return f.caps }

func (f *fake) Show(s *form.Screen) error {
	f.shown = append(f.shown, s)
	return nil
}

func (f *fake) Read(context.Context) (form.Reply, error) {
	if len(f.replies) == 0 {
		return form.Reply{}, io.EOF
	}
	r := f.replies[0]
	f.replies = f.replies[1:]
	return r, nil
}

func (f *fake) Facts() []form.Fact {
	return []form.Fact{{Var: "TTYPE", Label: "Terminal type", Value: "fake-1"}, {Var: "SIZE", Value: "24 x 80"}}
}

// text is a shown screen as lines.
func text(s *form.Screen) string {
	rows := make([][]rune, s.Rows)
	for i := range rows {
		rows[i] = []rune(strings.Repeat(" ", s.Cols))
	}
	for _, p := range s.Pieces {
		col := p.Col
		if p.Attr != nil {
			col++
		}
		copy(rows[p.Row][col:], []rune(p.Text))
	}
	var b strings.Builder
	for _, r := range rows {
		b.WriteString(strings.TrimRight(string(r), " "))
		b.WriteByte('\n')
	}
	return b.String()
}

func enter(fields ...string) form.Reply {
	r := form.Reply{Key: form.Enter, Raw: "ENTER", Fields: map[string]string{}}
	for i := 0; i+1 < len(fields); i += 2 {
		r.Fields[fields[i]] = fields[i+1]
	}
	return r
}

func key(k form.Key) form.Reply { return form.Reply{Key: k, Raw: string(k), Cursor: form.NoPos} }

func users(t *testing.T) *auth.Users {
	u, err := auth.New(plugintest.Users(t))
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func run(t *testing.T, f *fake, s form.Session) error {
	t.Helper()
	if f.caps.Rows == 0 {
		f.caps.Rows, f.caps.Cols = 24, 80
	}
	return Run(context.Background(), f, s)
}

// seen checks that screen i shows every want.
func seen(t *testing.T, f *fake, i int, want ...string) {
	t.Helper()
	if i >= len(f.shown) {
		t.Fatalf("screen %d not shown (%d shown)", i, len(f.shown))
	}
	got := text(f.shown[i])
	for _, w := range want {
		if !strings.Contains(got, w) {
			t.Errorf("screen %d (%s) lacks %q:\n%s", i, f.shown[i].Name, w, got)
		}
	}
}

// Sign-on (a refusal, then the name shown kept), the menu, the fields
// panel, an unknown option, sign off.
func TestSignOnAndMenu(t *testing.T) {
	f := &fake{caps: form.Caps{Family: "char", Name: "FAKE", Labels: map[form.Key]string{form.PF(3): "F3"}}, replies: []form.Reply{
		enter("USERID", plugintest.User, "PASSWORD", "wrong"),
		enter("PASSWORD", plugintest.Password),
		enter("OPT", "1"),
		{Key: form.Enter, Raw: "Return", Cursor: form.Pos{Row: 3, Col: 24}, Fields: map[string]string{"F1": "hello", "F5": ""}},
		key(form.PF(12)),
		enter("OPT", "zz"),
		enter("OPT", "x"),
	}}
	if err := run(t, f, form.Session{Users: users(t), SignOn: true}); err != nil {
		t.Fatal(err)
	}
	seen(t, f, 0, "FAKE SIGN-ON", "fake-1", "F3 disconnect")
	seen(t, f, 1, "Sign-on refused", plugintest.User)
	seen(t, f, 2, "PIPELETTE FAKE FORMS MENU", plugintest.User)
	seen(t, f, 3, "FIELDS", "F3 back")
	seen(t, f, 4, `F1 = "hello"`, `F5 = ""`, "Key     Return", "row 4, column 25")
	seen(t, f, 5, "FORMS MENU")
	seen(t, f, 6, "Option ZZ is not on the menu.")
	if len(f.shown) != 7 {
		t.Errorf("%d screens", len(f.shown))
	}
}

// Three wrong sign-ons end the session; PF3 leaves without one.
func TestSignOnLocked(t *testing.T) {
	f := &fake{replies: []form.Reply{enter("USERID", "a"), enter("USERID", "b"), enter("USERID", "c")}}
	if err := run(t, f, form.Session{Users: users(t), SignOn: true}); err == nil {
		t.Error("no error after three refusals")
	}
	seen(t, f, len(f.shown)-1, "Too many attempts")
	f = &fake{replies: []form.Reply{key(form.PF(3))}}
	if err := run(t, f, form.Session{Users: users(t), SignOn: true}); err != nil || len(f.shown) != 1 {
		t.Errorf("PF3: %v, %d screens", err, len(f.shown))
	}
	// Nobody known and no sign-on asked: nothing shown.
	f = &fake{}
	if err := run(t, f, form.Session{}); err != nil || len(f.shown) != 0 {
		t.Errorf("no user: %v, %d screens", err, len(f.shown))
	}
}

// A 5250 sees its own panels and messages; the user hint fills the
// sign-on field and is used when the field comes back empty-handed.
func TestFamily5250(t *testing.T) {
	f := &fake{caps: form.Caps{Family: "5250", Labels: map[form.Key]string{form.PF(3): "F3"}}, replies: []form.Reply{
		enter("PASSWORD", "wrong"),
		enter("PASSWORD", plugintest.Password),
		enter("OPT", "7"),
		enter("OPT", "5"),
		key(form.PF(3)),
		enter("OPT", "90"),
	}}
	if err := run(t, f, form.Session{Users: users(t), SignOn: true, UserHint: "TEST", Message: "I906 not checkable"}); err != nil {
		t.Fatal(err)
	}
	seen(t, f, 0, "Sign On", "TEST", "I906 not checkable")
	seen(t, f, 1, "CPF1120")
	seen(t, f, 2, "5250 TEST MENU")
	seen(t, f, 3, "Selection 7 is not on the menu.")
	seen(t, f, 4, "24 rows x 80 columns", "24 F3=Exit")
}

// The protocol's command hook comes first on the command line; its
// variables are on every panel.
func TestHooks(t *testing.T) {
	var got string
	hooks := Hooks{
		Command: func(_ context.Context, cmd string) (string, bool) {
			got = cmd
			return "done " + cmd, strings.HasPrefix(cmd, "IND$FILE")
		},
		Vars: map[string]string{"INDFILE": "IND$FILE usage"},
	}
	f := &fake{caps: form.Caps{Family: "3270", Name: "3270"}, replies: []form.Reply{
		enter("OPT", "IND$FILE GET x"),
		enter("OPT", "4"),
		key(form.PF(3)),
		key(form.PF(3)),
	}}
	if err := run(t, f, form.Session{User: "u", Hooks: hooks}); err != nil {
		t.Fatal(err)
	}
	if got != "4" {
		t.Errorf("hook last saw %q", got)
	}
	seen(t, f, 0, "3270 TEST MENU", "IND$FILE usage")
	seen(t, f, 1, "done IND$FILE GET x")
	seen(t, f, 2, "TERMINAL", "Signed in as    u")
}

// The keys panel shows each key; PF3 twice goes back.
func TestKeysPanel(t *testing.T) {
	f := &fake{caps: form.Caps{Family: "char"}, replies: []form.Reply{
		enter("OPT", "3"),
		key(form.PF(3)),
		{Key: form.PA1, Raw: "PA1", Cursor: form.NoPos, Data: []byte{0x6C}, Extra: map[string]string{"AIDHEX": "6C"}},
		enter("K1", "abc"),
		key(form.PF(3)),
		key(form.PF(3)),
		key(form.PF(3)),
	}}
	if err := run(t, f, form.Session{User: "u"}); err != nil {
		t.Fatal(err)
	}
	seen(t, f, 3, "Key       PA1", "Sequence  6C", "Cursor    none", "Bytes     6C", "Keys so far: PF3 PA1")
	seen(t, f, 4, "Key       ENTER", "Sequence  none", "Fields    1", "abc")
	seen(t, f, 6, "FORMS MENU")
}

func TestColoursAndTerminal(t *testing.T) {
	f := &fake{caps: form.Caps{Family: "char", Color: true}, replies: []form.Reply{
		enter("OPT", "2"), key(form.PF(3)), enter("OPT", "4"), key(form.PF(3)), key(form.PF(3)),
	}}
	if err := run(t, f, form.Session{User: "u"}); err != nil {
		t.Fatal(err)
	}
	seen(t, f, 1, "COLOURS", "Colour and highlighting in use")
	// Facts with a label are listed; those without are variables only.
	seen(t, f, 3, "Terminal type   fake-1")
	if strings.Contains(text(f.shown[3]), "24 x 80") {
		t.Error("an unlabelled fact listed")
	}
}

// Every panel of every family lays out on the screen sizes the
// terminals have.
func TestPanelsLayOut(t *testing.T) {
	for _, fam := range append(Panels.Families(), "char") {
		for _, sz := range [][2]int{{24, 80}, {27, 132}, {43, 80}} {
			for _, name := range Panels.Names(fam) {
				p, _ := Panels.Panel(fam, name)
				if _, err := form.Lay(p, form.Caps{Family: fam, Rows: sz[0], Cols: sz[1]}, map[string]string{"USER": "a_b+c%"}, ""); err != nil {
					t.Errorf("%s/%s at %dx%d: %v", fam, name, sz[0], sz[1], err)
				}
			}
		}
	}
}

func TestWholeScreen(t *testing.T) {
	p := wholeScreen(27, 132, "27 rows x 132 columns", "27 PF3 back")
	s, err := form.Lay(p, form.Caps{Rows: 27, Cols: 132}, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(text(s), "\n")
	if len(lines[0]) != 132 || !strings.HasPrefix(lines[0], " 1234567891") {
		t.Errorf("ruler %q", lines[0])
	}
	if !strings.HasPrefix(lines[1], " 02") || !strings.HasSuffix(lines[1], "02") || len(lines[1]) != 131 {
		t.Errorf("row 2 %q", lines[1])
	}
	if !strings.Contains(lines[13], "27 rows x 132 columns") {
		t.Errorf("middle %q", lines[13])
	}
	if !strings.HasPrefix(lines[26], " 27 PF3 back---") || !strings.HasSuffix(lines[26], "-+") || len(lines[26]) != 132 {
		t.Errorf("last %q", lines[26])
	}
}

// Every message is used, and every one used exists.
func TestCatalog(t *testing.T) {
	var srcs []string
	files, _ := filepath.Glob("*.go")
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		srcs = append(srcs, string(b))
	}
	missing, unused := cat.Check(srcs, form.FamilyKeys(cat, Panels.Families()...)...)
	if len(missing)+len(unused) > 0 {
		t.Errorf("missing %v, unused %v", missing, unused)
	}
}
