package plugin

import (
	"errors"
	"fmt"
)

// TerminalClass is what kind of device a terminal type is.
type TerminalClass string

const (
	// ClassStream is a character terminal: terminfo capabilities,
	// drawing, key decoding.
	ClassStream TerminalClass = "stream"
	// ClassBlock is a terminal that exchanges whole screens of fields
	// (IBM 3270, IBM 5250); it has no terminfo.
	ClassBlock TerminalClass = "block"
	// ClassPrinter is a printer (IBM 3287, 5250 printers).
	ClassPrinter TerminalClass = "printer"
)

// BlockFamily is the block data stream a terminal type speaks.
type BlockFamily string

const (
	Block3270 BlockFamily = "3270"
	Block5250 BlockFamily = "5250"
	// BlockHP is an HP terminal with format mode and page block mode
	// (HP 2392A Reference Manual 4-23, table 6-3): a stream terminal
	// that can also send screens of fields.
	BlockHP BlockFamily = "hp"
)

// TerminalMeta is what a terminal type is, beyond its name: its device
// class and, for a block terminal, a printer or a stream terminal with
// a block mode, its block facts. Every terminal type has one.
type TerminalMeta struct {
	Class TerminalClass `json:"class"`
	Block *BlockMeta    `json:"block,omitempty"`
}

// BlockMeta are a terminal type's block facts. For a block display,
// the family and both screens; for a printer, the family and model
// only; for a stream terminal with a block mode, the family only.
type BlockMeta struct {
	Family BlockFamily `json:"family"`
	// Term is the type as the terminal announces it, in upper case
	// (RFC 1576, RFC 1205): IBM-3279-2-E. Empty for a stream terminal,
	// which announces its terminfo name.
	Term string `json:"term,omitempty"`
	// Model is the machine type and model: 3279-2, 3477-FC.
	Model string `json:"model,omitempty"`
	// Rows and Cols are the default screen; 0 for a printer.
	Rows int `json:"rows,omitempty"`
	Cols int `json:"cols,omitempty"`
	// AltRows and AltCols are the alternate screen (3270 Erase/Write
	// Alternate, the 27x132 of a wide 5250); 0 when the model has none.
	AltRows int `json:"alt_rows,omitempty"`
	AltCols int `json:"alt_cols,omitempty"`
	// Color: a colour display (3279, 3477-FC...).
	Color bool `json:"color,omitempty"`
	// Extended: the 3270 "-E" types, with extended attributes and the
	// query (TN3270E).
	Extended bool `json:"extended,omitempty"`
	// Dynamic: IBM-DYNAMIC, the screen given by the query reply.
	Dynamic bool `json:"dynamic,omitempty"`
	// DBCS: a double-byte (DBCS) type, Japanese, Korean or Chinese
	// (5555, 5553).
	DBCS bool `json:"dbcs,omitempty"`
}

// Alternate is the screen a display uses for its largest picture: the
// alternate one, else the default one.
func (b *BlockMeta) Alternate() (rows, cols int) {
	if b.AltRows > 0 && b.AltCols > 0 {
		return b.AltRows, b.AltCols
	}
	return b.Rows, b.Cols
}

// Stream reports whether the terminal type is a character terminal.
func (m TerminalMeta) Stream() bool { return m.Class == ClassStream }

// Display reports whether the terminal type is a block display of
// family f.
func (m TerminalMeta) Display(f BlockFamily) bool {
	return m.Class == ClassBlock && m.Block != nil && m.Block.Family == f
}

// Printer reports whether the terminal type is a printer of family f.
func (m TerminalMeta) Printer(f BlockFamily) bool {
	return m.Class == ClassPrinter && m.Block != nil && m.Block.Family == f
}

// Validate checks the facts agree with the class.
func (m TerminalMeta) Validate() error {
	b := m.Block
	switch m.Class {
	case ClassStream:
		if b != nil && (b.Family != BlockHP || b.Term != "" || b.Rows != 0 || b.AltRows != 0) {
			return errors.New("terminal: a stream terminal's block facts are the family hp alone")
		}
	case ClassBlock:
		if b == nil || (b.Family != Block3270 && b.Family != Block5250) {
			return errors.New("terminal: a block display of family 3270 or 5250")
		}
		if b.Term == "" || b.Rows < 1 || b.Cols < 1 || (b.AltRows > 0) != (b.AltCols > 0) {
			return fmt.Errorf("terminal: %s: a block display has its TERM and its default screen", b.Term)
		}
	case ClassPrinter:
		if b == nil || (b.Family != Block3270 && b.Family != Block5250) || b.Term == "" {
			return errors.New("terminal: a printer of family 3270 or 5250, with its TERM")
		}
		if b.Rows != 0 || b.AltRows != 0 {
			return fmt.Errorf("terminal: %s: a printer has no screen", b.Term)
		}
	default:
		return fmt.Errorf("terminal: unknown class %q", m.Class)
	}
	return nil
}
