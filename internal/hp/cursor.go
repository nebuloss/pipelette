package hp

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Coord is one coordinate of a cursor address: absent, absolute (from
// 0) or relative to the cursor (signed).
type Coord struct {
	N   int
	Rel bool
	Set bool
}

// Abs is an absolute coordinate, 0-based.
func Abs(n int) Coord { return Coord{N: n, Set: true} }

// Rel is a coordinate relative to the cursor: positive is right or down.
func Rel(n int) Coord { return Coord{N: n, Rel: true, Set: true} }

func (c Coord) format() string {
	if c.Rel {
		return fmt.Sprintf("%+d", c.N)
	}
	return strconv.Itoa(c.N)
}

// Address is an ESC & a cursor address (4-8 to 4-11). Columns are the
// same on the screen and in memory; rows count from the top of the
// screen (Y) or of display memory (R, Memory). Either coordinate may be
// left out: the cursor keeps that one.
type Address struct {
	Col, Row Coord
	Memory   bool
}

// Sequence is ESC & a <col> c <row> Y|R, or the single-coordinate form,
// as the manual writes its examples (4-11).
func (a Address) Sequence() string {
	rowEnd := "Y"
	if a.Memory {
		rowEnd = "R"
	}
	var b strings.Builder
	b.WriteString("\x1b&a")
	switch {
	case a.Col.Set && a.Row.Set:
		b.WriteString(a.Col.format() + "c" + a.Row.format() + rowEnd)
	case a.Col.Set:
		b.WriteString(a.Col.format() + "C")
	case a.Row.Set:
		b.WriteString(a.Row.format() + rowEnd)
	}
	return b.String()
}

// CursorScreen moves the cursor to a screen row and column, 0-based:
// ESC & a <row> y <col> C (4-9), the form terminfo's cup uses.
func CursorScreen(row, col int) string { return fmt.Sprintf("\x1b&a%dy%dC", row, col) }

// CursorMemory moves the cursor to a row of display memory, rolling the
// text if needed: ESC & a <row> r <col> C (4-9).
func CursorMemory(row, col int) string { return fmt.Sprintf("\x1b&a%dr%dC", row, col) }

// CursorRelative moves the cursor by rows and columns, within display
// memory: ESC & a ±<col> c ±<row> R (4-10).
func CursorRelative(rows, cols int) string {
	return Address{Col: Rel(cols), Row: Rel(rows), Memory: true}.Sequence()
}

// Cursor sensing requests (4-8); the terminal answers with an address,
// ESC & a <col> c <row> R or Y, three digits each.
const (
	SenseAbsolute = "\x1ba"
	SenseRelative = "\x1b`"
)

// ParseAddress reads an ESC & a sequence: a cursor-sensing reply or an
// address sent to the terminal. Parameters are a signed number and a
// letter, lower case except the last (c/C column, y/Y screen row, r/R
// memory row).
func ParseAddress(s string) (Address, error) {
	params, final, err := parseParams(s, "\x1b&a")
	if err != nil {
		return Address{}, err
	}
	var a Address
	for _, p := range append(params, final) {
		c := Coord{N: p.n, Rel: p.signed, Set: true}
		switch p.letter {
		case 'c', 'C':
			a.Col = c
		case 'y', 'Y':
			a.Row = c
		case 'r', 'R':
			a.Row, a.Memory = c, true
		default:
			return Address{}, fmt.Errorf("hp: address parameter %q", p.letter)
		}
	}
	return a, nil
}

// param is one <number><letter> group of an HP parameterized sequence.
type param struct {
	n      int
	signed bool
	letter byte
}

var errSyntax = errors.New("hp: not a parameterized sequence")

// parseParams splits ESC <prefix> n1 l1 n2 l2 ... nk Lk: lower-case
// letters for all but the last group, an upper-case final letter
// (3-13). A group may have no number (0).
func parseParams(s, prefix string) (groups []param, final param, err error) {
	if !strings.HasPrefix(s, prefix) {
		return nil, param{}, errSyntax
	}
	s = s[len(prefix):]
	for s != "" {
		var p param
		i := 0
		if s[0] == '+' || s[0] == '-' {
			p.signed = true
			i++
		}
		j := i
		for j < len(s) && s[j] >= '0' && s[j] <= '9' {
			j++
		}
		if j == len(s) {
			return nil, param{}, errSyntax
		}
		if j > i {
			p.n, _ = strconv.Atoi(s[i:j])
		}
		if s[0] == '-' {
			p.n = -p.n
		}
		p.letter = s[j]
		s = s[j+1:]
		switch {
		case p.letter >= 'A' && p.letter <= 'Z' || p.letter == '@':
			if s != "" {
				return nil, param{}, errSyntax
			}
			return groups, p, nil
		case p.letter >= 'a' && p.letter <= 'z':
			groups = append(groups, p)
		default:
			return nil, param{}, errSyntax
		}
	}
	return nil, param{}, errSyntax
}
