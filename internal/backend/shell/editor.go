package shell

import (
	"fmt"
	"io"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/nebuloss/pipelette/internal/ldisc"
	"github.com/nebuloss/pipelette/internal/vfs"
)

// The shell edits its command line itself, as bash's readline does: the
// line discipline hands it raw input (no echo, no line editing, no
// signals) while the line is typed; the command runs in the modes as set.
// Keys:
//
//	Tab               complete a command (first word) or a path; a second
//	                  Tab lists the candidates
//	← → Home End      ^B ^F ^A ^E move;  Backspace ^H  Delete ^D  erase
//	↑ ↓               ^P ^N history;     ^U ^K ^W kill;  ^L clear screen
//	^C                abandon the line;  ^D on an empty line: end of input
//
// A session without echo (SSH exec, a pipe) keeps reading lines in
// canonical mode: there is no terminal to edit on.

// maxHistory is how many lines a shell remembers.
const maxHistory = 200

// readLine reads one command line, edited in place when the session
// echoes (it has a terminal), else in canonical mode.
func (sh *Shell) readLine(prompt string) (string, error) {
	ld := sh.S.LD()
	if m := ld.Modes(); !m.Has(ldisc.ECHO) || !m.Has(ldisc.ICANON) {
		fmt.Fprint(sh.S, prompt)
		return sh.S.ReadLine()
	}
	// Raw input, the modes untouched: what stty or the protocol changes
	// while the line is typed stays changed.
	ld.SetRawInput(true)
	defer ld.SetRawInput(false)
	e := &editor{sh: sh, prompt: prompt, hist: len(sh.history)}
	return e.run()
}

type editor struct {
	sh     *Shell
	prompt string
	line   []rune
	pos    int
	hist   int    // index in history; len: the line being typed
	draft  []rune // the line being typed, while browsing history
	tabbed bool   // the last key was an ambiguous Tab
	in     []byte // bytes read, not yet decoded
}

func (e *editor) out(s string) { io.WriteString(e.sh.S, s) }

func (e *editor) run() (string, error) {
	e.out(e.prompt)
	// What came after the previous line's Enter is typed ahead: it is
	// this line's start, and what is left after this one's is kept.
	e.in, e.sh.ahead = e.sh.ahead, nil
	defer func() {
		if len(e.in) > 0 {
			e.sh.ahead = append([]byte(nil), e.in...)
		}
	}()
	buf := make([]byte, 256)
	for {
		for len(e.in) > 0 {
			n, key := decodeKey(e.in)
			if n == 0 {
				break // an incomplete sequence: wait for the rest
			}
			e.in = e.in[n:]
			done, line, err := e.key(key)
			if done {
				return line, err
			}
		}
		n, err := e.sh.S.Read(buf)
		e.in = append(e.in, buf[:n]...)
		if err != nil && n == 0 {
			return "", err
		}
	}
}

// Keys, as decodeKey names them.
const (
	kLeft    = "left"
	kRight   = "right"
	kUp      = "up"
	kDown    = "down"
	kHome    = "home"
	kEnd     = "end"
	kDelete  = "delete"
	kUnknown = "unknown"
)

// decodeKey reads one key from b: n bytes and its name, a control
// character as itself, or a printable rune; n is 0 when b holds only the
// start of a sequence.
func decodeKey(b []byte) (int, string) {
	if b[0] == 0x1b {
		if len(b) == 1 {
			return 0, "" // the rest of a sequence may come byte by byte
		}
		if b[1] != '[' && b[1] != 'O' {
			return 2, kUnknown // Alt-key
		}
		for i := 2; i < len(b); i++ {
			c := b[i]
			if c >= 0x40 && c <= 0x7e {
				return i + 1, csiKey(b[1], string(b[2:i]), c)
			}
		}
		if len(b) > 16 {
			return len(b), kUnknown
		}
		return 0, ""
	}
	if b[0] < 0x20 || b[0] == 0x7f {
		return 1, string(b[:1])
	}
	if !utf8.FullRune(b) {
		return 0, ""
	}
	r, n := utf8.DecodeRune(b)
	return n, string(r)
}

func csiKey(intro byte, params string, final byte) string {
	switch final {
	case 'A':
		return kUp
	case 'B':
		return kDown
	case 'C':
		return kRight
	case 'D':
		return kLeft
	case 'H':
		return kHome
	case 'F':
		return kEnd
	case '~':
		switch params {
		case "1", "7":
			return kHome
		case "4", "8":
			return kEnd
		case "3":
			return kDelete
		}
	}
	return kUnknown
}

// key applies one key; done with the line (or an error) when finished.
func (e *editor) key(k string) (bool, string, error) {
	// The special characters as stty set them: erase, kill, word erase,
	// interrupt and end of file mean what ^?, ^U, ^W, ^C and ^D do here.
	if len(k) == 1 {
		cc := e.sh.S.LD().Modes().CC
		for f, as := range map[ldisc.CC]string{ldisc.VERASE: "\x7f", ldisc.VKILL: "\x15", ldisc.VWERASE: "\x17", ldisc.VINTR: "\x03", ldisc.VEOF: "\x04"} {
			if cc[f] != ldisc.Disabled && k[0] == cc[f] {
				k = as
				break
			}
		}
	}
	tab := false
	defer func() { e.tabbed = tab }()
	// Enter may come as CR LF (or CR NUL): the LF after a CR is the same
	// key, whichever line it reaches.
	afterCR := e.sh.afterCR
	e.sh.afterCR = k == "\r"
	if afterCR && (k == "\n" || k == "\x00") {
		return false, "", nil
	}
	switch k {
	case "\r", "\n":
		e.end()
		e.out("\n")
		line := string(e.line)
		e.remember(line)
		return true, line, nil
	case "\x03": // ^C
		e.end()
		e.out("^C\n")
		return true, "", ldisc.ErrInterrupted
	case "\x04": // ^D
		if len(e.line) == 0 {
			return true, "", io.EOF // the shell says "logout" after the prompt
		}
		e.deleteAt(e.pos)
	case "\t":
		tab = e.complete()
	case "\x7f", "\x08":
		if e.pos > 0 {
			e.pos--
			e.deleteAt(e.pos)
		}
	case kDelete:
		e.deleteAt(e.pos)
	case kLeft, "\x02":
		if e.pos > 0 {
			e.pos--
			e.out("\b")
		}
	case kRight, "\x06":
		if e.pos < len(e.line) {
			e.out(string(e.line[e.pos]))
			e.pos++
		}
	case kHome, "\x01":
		e.pos = 0
		e.redraw()
	case kEnd, "\x05":
		e.end()
	case kUp, "\x10":
		e.browse(-1)
	case kDown, "\x0e":
		e.browse(+1)
	case "\x15": // ^U: kill to the start
		e.line = append([]rune{}, e.line[e.pos:]...)
		e.pos = 0
		e.redraw()
	case "\x0b": // ^K: kill to the end
		e.line = e.line[:e.pos]
		e.redraw()
	case "\x17": // ^W: kill the word before
		i := e.pos
		for i > 0 && e.line[i-1] == ' ' {
			i--
		}
		for i > 0 && e.line[i-1] != ' ' {
			i--
		}
		e.line = append(e.line[:i:i], e.line[e.pos:]...)
		e.pos = i
		e.redraw()
	case "\x0c": // ^L
		e.out("\x1b[H\x1b[2J")
		e.redraw()
	default:
		r, _ := utf8.DecodeRuneInString(k)
		if len(k) == 0 || k == kUnknown || r < 0x20 || len([]rune(k)) != 1 {
			return false, "", nil // a key the editor does not use
		}
		e.insert([]rune(k))
	}
	return false, "", nil
}

// insert adds rs at the cursor; past ldisc.MaxLine, as a canonical
// terminal does, the rest is refused with a bell.
func (e *editor) insert(rs []rune) {
	if room := ldisc.MaxLine - len(e.line); len(rs) > room {
		rs = rs[:max(room, 0)]
		e.out("\a")
		if len(rs) == 0 {
			return
		}
	}
	if e.pos == len(e.line) {
		e.line = append(e.line, rs...) // at the end: in place
	} else {
		e.line = append(e.line[:e.pos:e.pos], append(rs, e.line[e.pos:]...)...)
	}
	e.pos += len(rs)
	if e.pos == len(e.line) {
		e.out(string(rs)) // typed at the end: just echo
		return
	}
	e.redraw()
}

func (e *editor) deleteAt(i int) {
	if i < 0 || i >= len(e.line) {
		return
	}
	e.line = append(e.line[:i:i], e.line[i+1:]...)
	e.redraw()
}

// end moves the cursor after the last character.
func (e *editor) end() {
	if e.pos < len(e.line) {
		e.out(string(e.line[e.pos:]))
		e.pos = len(e.line)
	}
}

// redraw writes the prompt and the line again, clears what followed, and
// puts the cursor back at pos.
func (e *editor) redraw() {
	e.out("\r" + e.prompt + string(e.line) + "\x1b[K")
	if back := len(e.line) - e.pos; back > 0 {
		e.out(fmt.Sprintf("\x1b[%dD", back))
	}
}

func (e *editor) remember(line string) {
	h := &e.sh.history
	if strings.TrimSpace(line) == "" || (len(*h) > 0 && (*h)[len(*h)-1] == line) {
		return
	}
	*h = append(*h, line)
	if len(*h) > maxHistory {
		*h = (*h)[len(*h)-maxHistory:]
	}
}

// browse moves in the history by d, keeping the line being typed.
func (e *editor) browse(d int) {
	h := e.sh.history
	i := e.hist + d
	if i < 0 || i > len(h) {
		e.out("\a")
		return
	}
	if e.hist == len(h) {
		e.draft = append([]rune{}, e.line...)
	}
	e.hist = i
	if i == len(h) {
		e.line = append([]rune{}, e.draft...)
	} else {
		e.line = []rune(h[i])
	}
	e.pos = len(e.line)
	e.redraw()
}

// complete completes the word before the cursor: a command name for the
// first word, else a path. One candidate: written out (a space after a
// command or a file, a slash after a directory). Several: their common
// part, and a bell; the next Tab lists them. Reports whether it stayed
// ambiguous.
func (e *editor) complete() bool {
	start := e.pos
	for start > 0 && e.line[start-1] != ' ' {
		start--
	}
	word := string(e.line[start:e.pos])
	first := strings.TrimSpace(string(e.line[:start])) == ""
	var cands []string
	if first && !strings.Contains(word, "/") {
		for _, n := range Commands.Names() {
			if strings.HasPrefix(n, word) {
				cands = append(cands, n+" ")
			}
		}
	} else {
		cands = e.paths(word)
	}
	switch len(cands) {
	case 0:
		e.out("\a")
		return false
	case 1:
		e.insert([]rune(cands[0][len(word):]))
		return false
	}
	common := cands[0]
	for _, c := range cands[1:] {
		for !strings.HasPrefix(c, common) {
			// By character, not byte: café and cafè share a byte.
			_, n := utf8.DecodeLastRuneInString(common)
			common = common[:len(common)-n]
		}
	}
	if len(common) > len(word) {
		e.insert([]rune(common[len(word):]))
		return true
	}
	if !e.tabbed {
		e.out("\a")
		return true
	}
	e.list(cands)
	return true
}

// paths are the entries a path word may complete to, each as the whole
// word: "dir/" for a directory, "file " for a file.
func (e *editor) paths(word string) []string {
	files := e.sh.S.Files()
	if files == nil {
		return nil
	}
	dir, base := "", word
	if i := strings.LastIndex(word, "/"); i >= 0 {
		dir, base = word[:i+1], word[i+1:]
	}
	list, err := files.List(vfs.Join(e.sh.Cwd, dir+"."))
	if err != nil {
		return nil
	}
	var out []string
	for _, f := range list {
		n := f.Name()
		if !strings.HasPrefix(n, base) || (base == "" && strings.HasPrefix(n, ".")) {
			continue
		}
		if f.IsDir() {
			out = append(out, dir+n+"/")
		} else {
			out = append(out, dir+n+" ")
		}
	}
	sort.Strings(out)
	return out
}

// list writes the candidates in columns under the line, then the prompt
// and the line again.
func (e *editor) list(cands []string) {
	e.end()
	names := make([]string, len(cands))
	width := 0
	for i, c := range cands {
		c = strings.TrimSuffix(c, " ")
		if j := strings.LastIndex(strings.TrimSuffix(c, "/"), "/"); j >= 0 {
			c = c[j+1:]
		}
		names[i] = c
		width = max(width, len(c)+2)
	}
	cols := max(1, e.sh.S.Size().Cols/width)
	var b strings.Builder
	b.WriteString("\n")
	for i, n := range names {
		if i > 0 && i%cols == 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "%-*s", width, n)
	}
	b.WriteString("\n")
	e.out(b.String())
	e.redraw()
}
