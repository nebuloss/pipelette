// Package shell is the emulated shell backend: a prompt and built-in
// commands working on the session's in-memory files. Nothing is executed
// on the host. Commands are extensions: each registers in Commands.
package shell

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/nebuloss/pipelette/internal/ldisc"
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/session"
	"github.com/nebuloss/pipelette/internal/version"
)

// Command is a built-in command.
type Command struct {
	// Usage is the argument synopsis shown by help ("[-l] [path...]").
	Usage string
	// Run executes the command and returns its exit status.
	Run func(c *Context) int
}

// Commands is the command registry.
var Commands = plugin.NewRegistry[Command]("shell command")

// The texts users see (welcome text, command summaries and usage) are
// resources, embedded from text/.
//
//go:embed res/text/motd.txt
var motd string

//go:embed res/text/commands.json
var commandsJSON []byte

//go:embed res/text/keys.txt
var keysIntro string

type commandText struct {
	Summary string `json:"summary"`
	Usage   string `json:"usage"`
}

var commandTexts = func() map[string]commandText {
	var m map[string]commandText
	if err := json.Unmarshal(commandsJSON, &m); err != nil {
		panic("shell: text/commands.json: " + err.Error())
	}
	return m
}()

// Register adds a built-in command; its summary and usage come from
// text/commands.json (or an extension's own call to RegisterText).
func Register(name string, run func(c *Context) int) {
	t, ok := commandTexts[name]
	if !ok {
		panic("shell: no text for command " + name + " in text/commands.json")
	}
	Commands.Register(plugin.Info{
		Name: name, Summary: t.Summary, Reference: "built-in command", Maturity: plugin.Stable,
	}, Command{Usage: t.Usage, Run: run})
}

// RegisterText adds the texts of a command defined outside this package,
// before its Register call.
func RegisterText(name, summary, usage string) {
	commandTexts[name] = commandText{Summary: summary, Usage: usage}
}

// Options are "backend_options".
type Options struct {
	// Motd replaces the welcome text.
	Motd *string `json:"motd,omitempty"`
	// Hostname appears in the prompt (default "pipelette").
	Hostname string `json:"hostname,omitempty"`
}

// optionsJSON describes the options for the admin UI.
//
//go:embed res/options.json
var optionsJSON []byte

func init() {
	plugin.AddLister(Commands)
	plugin.Backends.Register(plugin.Info{
		Name:      "shell",
		Summary:   "emulated shell with built-in commands (nothing runs on the host)",
		Reference: "built-in; commands listed under \"shell command\"",
		Maturity:  plugin.Experimental,
		Options:   plugin.MustFields(optionsJSON),
		Landing: &plugin.Landing{
			Title:    "Shell",
			Phrase:   "the shell",
			Group:    plugin.GroupShell,
			Emulates: "Unix (POSIX)",
			Device:   plugin.DeviceStream,
		},
	}, func(raw json.RawMessage) (plugin.Backend, error) {
		o := Options{Hostname: "pipelette"}
		if err := plugin.DecodeOptions(raw, &o); err != nil {
			return nil, err
		}
		return &Backend{o: o}, nil
	})
}

// DefaultMotd is the welcome text (text/motd.txt, {version} replaced).
var DefaultMotd = strings.ReplaceAll(motd, "{version}", version.Version)

// Backend is the shell backend.
type Backend struct{ o Options }

// Shell is one running shell's state.
type Shell struct {
	S        *session.Session
	Cwd      string
	Hostname string
	exit     bool
	status   int
	history  []string // the lines typed, for ↑ and ↓
	afterCR  bool     // the last key was CR: an LF next is the same Enter
	ahead    []byte   // read after the Enter that ended a line: typed ahead
}

// Context is what a command receives.
type Context struct {
	Ctx   context.Context
	Shell *Shell
	S     *session.Session
	Args  []string
	Out   io.Writer
}

// Printf writes to the session.
func (c *Context) Printf(format string, a ...any) { fmt.Fprintf(c.Out, format, a...) }

// Errorf writes "name: message" and returns status 1.
func (c *Context) Errorf(format string, a ...any) int {
	fmt.Fprintf(c.Out, "%s: %s\n", c.Args[0], fmt.Sprintf(format, a...))
	return 1
}

// Interrupted reports, without blocking, whether the client sent an
// interrupt (^C, telnet IP, SSH signal) or the session ended. Long
// running commands poll it.
func (c *Context) Interrupted() bool {
	for {
		select {
		case e := <-c.S.Events():
			if e.Kind == session.EventSignal && (e.Name == "INT" || e.Name == "QUIT") {
				return true
			}
		case <-c.S.Done():
			return true
		case <-c.Ctx.Done():
			return true
		default:
			return false
		}
	}
}

// TypeAhead returns, once, what the client sent after the command line
// in the same burst: the line editor read it, and the next line or a
// command reading the session (kermit) must not lose it.
func (c *Context) TypeAhead() []byte {
	b := c.Shell.ahead
	c.Shell.ahead = nil
	return b
}

// New returns a shell for s.
func New(s *session.Session, hostname string) *Shell {
	if hostname == "" {
		hostname = "pipelette"
	}
	return &Shell{S: s, Cwd: "/", Hostname: hostname}
}

// Run is the interactive loop.
func (b *Backend) Run(ctx context.Context, s *session.Session) error {
	// Line mode is needed to read commands; echo and output processing
	// stay as the protocol negotiated them (an SSH session without a
	// terminal has neither).
	ld := s.LD()
	m := ld.Modes()
	m.Set(ldisc.ICANON, true)
	ld.SetModes(m)
	sh := New(s, b.o.Hostname)
	motd := DefaultMotd
	if b.o.Motd != nil {
		motd = *b.o.Motd
	}
	fmt.Fprint(s, motd)
	for !sh.exit {
		user := s.User()
		if user == "" {
			user = "guest"
		}
		line, err := sh.readLine(fmt.Sprintf("%s@%s:%s$ ", user, sh.Hostname, sh.Cwd))
		switch {
		case errors.Is(err, ldisc.ErrInterrupted):
			if !s.LD().Modes().Has(ldisc.ECHO) {
				fmt.Fprint(s, "\n") // the editor wrote its own ^C and newline
			}
			continue
		case err == io.EOF:
			select {
			case <-s.Done():
			default:
				fmt.Fprint(s, "logout\n")
			}
			return nil
		case err != nil:
			fmt.Fprintf(s, "\n%v\n", err)
			continue
		}
		sh.Exec(ctx, line)
	}
	return nil
}

// Exec runs one command line and returns its exit status. SSH "exec"
// requests use it directly.
func (sh *Shell) Exec(ctx context.Context, line string) int {
	args, err := Split(line)
	if err != nil {
		fmt.Fprintf(sh.S, "pipelette: %v\n", err)
		sh.status = 2
		return 2
	}
	if len(args) == 0 {
		return sh.status
	}
	cmd, _, err := Commands.Lookup(args[0])
	if err != nil {
		fmt.Fprintf(sh.S, "pipelette: %s: command not found (try 'help')\n", args[0])
		sh.status = 127
		return 127
	}
	c := &Context{Ctx: ctx, Shell: sh, S: sh.S, Args: args, Out: sh.S}
	sh.status = cmd.Run(c)
	return sh.status
}

// Exit makes the interactive loop end after the current command.
func (sh *Shell) Exit(status int) {
	sh.exit = true
	sh.status = status
}

// Split cuts a command line into words: blanks separate words, single
// quotes keep everything, double quotes allow \" \\ \$ \`, a backslash
// outside quotes escapes the next character.
func Split(line string) ([]string, error) {
	var (
		words []string
		cur   strings.Builder
		in    bool
		quote rune
		esc   bool
	)
	for _, r := range line {
		switch {
		case esc:
			if quote == '"' && !strings.ContainsRune("\"\\$`", r) {
				cur.WriteRune('\\')
			}
			cur.WriteRune(r)
			esc = false
		case quote == '\'':
			if r == '\'' {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case quote == '"':
			switch r {
			case '"':
				quote = 0
			case '\\':
				esc = true
			default:
				cur.WriteRune(r)
			}
		case r == '\\':
			esc, in = true, true
		case r == '\'' || r == '"':
			quote, in = r, true
		case r == ' ' || r == '\t' || r == '\n' || r == '\r':
			if in {
				words = append(words, cur.String())
				cur.Reset()
				in = false
			}
		default:
			cur.WriteRune(r)
			in = true
		}
	}
	if quote != 0 {
		return nil, errors.New("unterminated quote")
	}
	if esc {
		return nil, errors.New("trailing backslash")
	}
	if in {
		words = append(words, cur.String())
	}
	return words, nil
}
