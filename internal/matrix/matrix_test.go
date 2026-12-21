package matrix_test

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nebuloss/pipelette/internal/admin/termclient"
	"github.com/nebuloss/pipelette/internal/auth"
	"github.com/nebuloss/pipelette/internal/model"
	"github.com/nebuloss/pipelette/internal/plugin"
	_ "github.com/nebuloss/pipelette/internal/plugins"
	"github.com/nebuloss/pipelette/internal/plugintest"
	"github.com/nebuloss/pipelette/internal/server"
	"github.com/nebuloss/pipelette/internal/session"
	"github.com/nebuloss/pipelette/internal/term"
	"github.com/nebuloss/pipelette/internal/term/vtscreen"
)

// The matrix: protocol x terminal type x application, generated from
// the registries.
//
//   - Protocols: plugin.Protocols whose ServerMeta says they run
//     terminal sessions (Emulation). The others (FTP, the small
//     services, the proxies) carry no terminal and are skipped by that
//     metadata. The client is the web terminal's (admin/termclient),
//     the one client of every terminal protocol pipelette has, so a
//     protocol it has no client for (ServerMeta.Terminal false) is
//     skipped with that reason.
//   - Terminal types: one of each kind in term.Profiles, the kind being
//     the device class, the block family and, for a 3270, whether it is
//     an extended (TN3270E) type: model.DefaultTerm for the plain
//     character terminal, else the first by name.
//   - Applications: every plugin.Backends entry.
//
// The binding decides what is valid: termclient.Check for the client
// (a block display needs a protocol with records; a printer has no
// client device), the server's runBackend for the application (an
// application whose device is not a form gives way to the forms one on
// a block terminal, and the log says so). Each valid combination is a
// real session, opened as the admin terminal opens one (server.Connect,
// signed in already, its TERM announced through the protocol's own
// negotiation where it has one), and checked for what every application
// does: something is drawn, the session runs the expected application on
// the expected device, it ends cleanly when the terminal goes, and
// nothing is logged as an error.

// probe is what a diagnostic application is sent.
const probe = "matrix"

// size is the terminal's: 25 rows so a 3270 or 5250 screen and its
// operator information line fit.
var size = termclient.Size{Cols: 80, Rows: 25}

// kind is what one representative terminal type stands for.
type kind struct {
	class    plugin.TerminalClass
	family   plugin.BlockFamily
	extended bool
}

func (k kind) String() string {
	s := string(k.class)
	if k.family != "" {
		s += "-" + string(k.family)
	}
	if k.extended {
		s += "e"
	}
	return s
}

// terminal is a representative terminal type.
type terminal struct {
	kind kind
	name string // term.Profiles name
	// announce is the TERM the client sends: the type as the terminal
	// announces it (IBM-3279-2-E), else the name.
	announce string
	// rows are the screen rows the host draws on: a block display's
	// default screen, without the operator information line the web
	// terminal draws below it; else the whole terminal.
	rows int
}

// terminals picks one terminal type of each kind in term.Profiles.
func terminals(t *testing.T) []terminal {
	t.Helper()
	byKind := map[kind]terminal{}
	var order []kind
	for _, n := range term.Profiles.Names() {
		p, _, err := term.Profiles.Lookup(n)
		if err != nil {
			t.Fatal(err)
		}
		m := p.Device()
		k := kind{class: m.Class}
		announce, rows := n, size.Rows
		if m.Class == plugin.ClassBlock {
			rows = m.Block.Rows
		}
		if m.Block != nil {
			k.family = m.Block.Family
			k.extended = m.Block.Extended
			if m.Block.Term != "" {
				announce = m.Block.Term
			}
		}
		cur, seen := byKind[k]
		if !seen {
			order = append(order, k)
		}
		if !seen || (n == model.DefaultTerm && cur.name != n) {
			byKind[k] = terminal{kind: k, name: n, announce: announce, rows: rows}
		}
	}
	out := make([]terminal, 0, len(order))
	for _, k := range order {
		out = append(out, byKind[k])
	}
	return out
}

// combo is one session of the matrix.
type combo struct {
	proto    plugin.Info
	term     terminal
	backend  plugin.Info
	listener string
}

func (c combo) wantBackend() string {
	if c.term.kind.class == plugin.ClassBlock && c.backend.Landing.Device != plugin.DeviceForm {
		return model.FormBackend
	}
	return c.backend.Name
}

func TestMatrix(t *testing.T) {
	logs := &logBuffer{}
	srv := server.New(slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
		server.Options{StateDir: t.TempDir()})
	t.Cleanup(func() {
		done := make(chan struct{})
		go func() { srv.Shutdown(); close(done) }()
		select {
		case <-done:
		case <-time.After(plugintest.Timeout):
			t.Error("the server did not stop in time")
		}
	})

	terms := terminals(t)
	backends := plugin.Backends.Infos()
	var combos []combo
	type skip struct{ name, why string }
	var skips []skip
	var refused []skip
	for _, p := range plugin.Protocols.Infos() {
		switch {
		case p.Server == nil || !p.Server.Emulation:
			skips = append(skips, skip{p.Name, "ServerMeta.Emulation is false: its connections are no terminal sessions"})
			continue
		case !p.Server.Terminal:
			skips = append(skips, skip{p.Name, "ServerMeta.Terminal is false: admin/termclient has no client for it, and the matrix has no other"})
			continue
		}
		for _, tt := range terms {
			if err := termclient.Check(p.Name, tt.announce); err != nil {
				refused = append(refused, skip{p.Name + "/" + tt.name, err.Error()})
				if tt.kind.class == plugin.ClassStream {
					t.Errorf("%s/%s: a character terminal binds on every terminal protocol: %v", p.Name, tt.name, err)
				}
				continue
			}
			for _, b := range backends {
				combos = append(combos, combo{proto: p, term: tt, backend: b,
					listener: fmt.Sprintf("m-%s-%s-%s", p.Name, tt.name, b.Name)})
			}
		}
	}

	// Every listener is opened first, one after the other: they share
	// the state directory (SSH host keys made once).
	for _, c := range combos {
		l := model.Listener{Name: c.listener, Proto: c.proto.Name, Addr: "127.0.0.1:0", Backend: c.backend.Name}
		if !c.proto.Server.ReportsTerm {
			// The protocol says no TERM: the server's type is the
			// session's, as a real server of it is set up.
			l.Term = c.term.name
		}
		plugintest.SetUsers(t, srv, l.Name, l.Proto, plugintest.Users(t))
		if _, err := srv.Open(l); err != nil {
			t.Fatalf("%s: %v", c.listener, err)
		}
	}

	t.Logf("matrix: %d terminal kinds (%s), %d applications; %d sessions, %d bindings refused, %d protocols skipped",
		len(terms), kinds(terms), len(backends), len(combos), len(refused), len(skips))
	for _, s := range skips {
		t.Run("skip/"+s.name, func(t *testing.T) { t.Skip(s.why) })
	}
	for _, r := range refused {
		// What the binding refuses is documented behaviour (the admin
		// API answers it before connecting): checked above, listed here.
		t.Run("refused/"+r.name, func(t *testing.T) { t.Log(r.why) })
	}
	t.Run("session", func(t *testing.T) {
		for _, c := range combos {
			t.Run(c.proto.Name+"/"+c.term.name+"/"+c.backend.Name, func(t *testing.T) {
				t.Parallel()
				run(t, srv, logs, c)
			})
		}
	})
}

func kinds(ts []terminal) string {
	var s []string
	for _, t := range ts {
		s = append(s, t.kind.String()+"="+t.name)
	}
	return strings.Join(s, " ")
}

// run opens one session and checks it.
func run(t *testing.T, srv *server.Server, logs *logBuffer, c combo) {
	user := plugintest.AccountName(c.proto.Name, plugintest.User)
	remote := &auth.SignedInAddr{Addr: &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 50000},
		User: user, Term: c.term.announce, Terminal: "matrix"}
	conn, err := srv.Connect(c.listener, remote)
	if err != nil {
		t.Fatal(err)
	}
	scr := &screen{s: vtscreen.New(vtscreen.Options{Cols: size.Cols, Rows: size.Rows})}
	in := make(chan []byte)
	done := make(chan error, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		done <- termclient.Run(ctx, c.proto.Name, conn, termclient.Term{
			Input: in, Resize: make(chan termclient.Size), Output: scr.write, Size: size,
			User: user, TermType: c.term.announce,
		})
	}()
	fail := func(format string, args ...any) {
		t.Helper()
		t.Fatalf("%s\nscreen:\n%s\nlog:\n%s", fmt.Sprintf(format, args...), scr, logs.of(c.listener))
	}

	// The application draws its first screen (or prompt). A diagnostic
	// one shows only what it is sent: it is sent a word.
	if c.backend.Landing.Group == plugin.GroupDiagnostic && c.wantBackend() == c.backend.Name {
		in <- []byte(probe)
	}
	if !waitFor(func() bool { return scr.drawn(c.term.rows) }) {
		fail("nothing drawn")
	}
	// It is the application the binding says, on the device it says.
	var sess *session.Session
	if !waitFor(func() bool {
		if ss := srv.Sessions(c.listener); len(ss) == 1 && ss[0].Fact("backend") != "" {
			sess = ss[0]
			return true
		}
		return false
	}) {
		fail("no session running a backend")
	}
	if got, want := sess.Fact("backend"), c.wantBackend(); got != want {
		fail("backend %q, want %q", got, want)
	}
	if got, want := sess.Channel() != nil, c.term.kind.class == plugin.ClassBlock; got != want {
		fail("record channel %v, want %v", got, want)
	}
	if c.wantBackend() != c.backend.Name {
		if !waitFor(func() bool {
			l := logs.of(c.listener)
			return strings.Contains(l, "running the forms application instead of the backend") &&
				strings.Contains(l, "backend="+c.backend.Name+" ")
		}) {
			fail("the replacement of %s by %s is not logged", c.backend.Name, c.wantBackend())
		}
	}

	t.Logf("screen:\n%s", scr)

	// The terminal goes: the session ends, cleanly.
	close(in)
	select {
	case err := <-done:
		if err != nil {
			fail("the terminal ended with %v", err)
		}
	case <-time.After(plugintest.Timeout):
		fail("the terminal did not end")
	}
	if !waitFor(func() bool {
		return len(srv.Sessions(c.listener)) == 0 && strings.Contains(logs.of(c.listener), `msg="Session closed"`)
	}) {
		fail("the session did not end")
	}
	if l := logs.of(c.listener); strings.Contains(l, "level=ERROR") {
		fail("an error was logged")
	}
}

// waitFor polls cond until it holds or plugintest.Timeout passes.
func waitFor(cond func() bool) bool {
	deadline := time.Now().Add(plugintest.Timeout)
	for {
		if cond() {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// screen is the terminal's screen, what termclient shows the browser.
type screen struct {
	mu sync.Mutex
	s  *vtscreen.Screen
}

func (s *screen) write(p []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.s.Write(p)
	return nil
}

// drawn reports whether the host drew a word (three letters or more)
// on the screen: text, not a stray byte of a control sequence the
// screen does not know (HP's ESC * s ^), nor the web terminal's own
// notes, which are faint (SSH's host key), or its operator information
// line, which is below rows.
func (s *screen) drawn(rows int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	cols := size.Cols
	for r := range min(rows, size.Rows) {
		line := make([]rune, cols)
		for c := range cols {
			if cell := s.s.At(r, c); !cell.Faint {
				line[c] = cell.R
			} else {
				line[c] = ' '
			}
		}
		if word.MatchString(string(line)) {
			return true
		}
	}
	return false
}

var word = regexp.MustCompile(`[A-Za-z]{3,}`)

func (s *screen) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.s.String()
}

// logBuffer keeps the server's log, one line per record (slog's text
// handler, which writes each record whole).
type logBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *logBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

// of is the log of one listener.
func (b *logBuffer) of(listener string) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out strings.Builder
	key := " listener=" + listener + " "
	for _, line := range strings.SplitAfter(b.buf.String(), "\n") {
		if strings.Contains(line, key) {
			out.WriteString(line)
		}
	}
	return out.String()
}
