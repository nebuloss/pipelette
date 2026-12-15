// Package screen is the abstract drawing language test screens are
// written in. A terminal profile turns these operations into its own
// control sequences, or reports one as unsupported; screens never write
// escape sequences themselves, so every screen works on every terminal
// type and every terminal type gets every screen.
package screen

import "errors"

// ErrUnsupported is returned by an operation the terminal cannot do.
var ErrUnsupported = errors.New("not supported by this terminal")

// ColorKind tells how a Color is given.
type ColorKind uint8

const (
	ColorDefault ColorKind = iota
	ColorIndexed
	ColorRGB
)

// Color is a foreground or background colour.
type Color struct {
	Kind    ColorKind
	Index   int
	R, G, B uint8
}

// Indexed and RGB build colours.
func Indexed(i int) Color          { return Color{Kind: ColorIndexed, Index: i} }
func RGB(r, g, b uint8) Color      { return Color{Kind: ColorRGB, R: r, G: g, B: b} }
func (c Color) IsDefault() bool    { return c.Kind == ColorDefault }
func (c Color) Equal(o Color) bool { return c == o }

// Attr is a set of rendition attributes plus colours.
type Attr struct {
	Bold, Dim, Italic, Underline, Blink, Reverse, Invisible, Strike bool
	Fg, Bg                                                          Color
}

// LineSize is a DEC line size (DECSWL, DECDWL, DECDHL).
type LineSize uint8

const (
	SingleWidth LineSize = iota
	DoubleWidth
	DoubleHeightTop
	DoubleHeightBottom
)

// Charset selects a character set for Text.
type Charset uint8

const (
	// ASCII is the normal set (with UTF-8 when the terminal allows).
	ASCII Charset = iota
	// LineDrawing is the DEC Special Graphics set; Text then takes the
	// VT100 letters (q = horizontal line, x = vertical, l k m j corners...).
	LineDrawing
	// UK is the United Kingdom national set (# is a pound sign).
	UK
)

// Writer draws on a terminal. Rows and columns count from 0. Errors are
// ErrUnsupported or a write error; after a write error the session is
// gone and drawing can stop.
type Writer interface {
	// Name is the terminal type drawing.
	Name() string
	Size() (cols, rows int)
	Has(feature Feature) bool

	Clear() error
	Move(row, col int) error
	ClearToEOL() error
	ClearToEOS() error
	Text(s string) error
	SetAttr(a Attr) error
	ResetAttr() error
	SetCharset(c Charset) error
	SetLineSize(s LineSize) error
	ScrollRegion(top, bottom int) error
	ResetScrollRegion() error
	ScrollUp() error
	ScrollDown() error
	InsertLine() error
	DeleteLine() error
	InsertChar() error
	DeleteChar() error
	SaveCursor() error
	RestoreCursor() error
	ShowCursor(visible bool) error
	Bell() error
	// Fill fills the screen with E, the VT100 alignment pattern (DECALN).
	Fill() error
	// Raw sends a capability by name with parameters; for tests of
	// terminal features no other operation covers.
	Raw(capability string, params ...any) error
	Flush() error
}

// Feature names something a terminal may or may not support, used by
// screens to declare what they need.
type Feature string

const (
	FeatureColor8      Feature = "colors-8"
	FeatureColor16     Feature = "colors-16"
	FeatureColor256    Feature = "colors-256"
	FeatureTrueColor   Feature = "truecolor"
	FeatureBold        Feature = "bold"
	FeatureUnderline   Feature = "underline"
	FeatureBlink       Feature = "blink"
	FeatureReverse     Feature = "reverse"
	FeatureDim         Feature = "dim"
	FeatureItalic      Feature = "italic"
	FeatureLineDrawing Feature = "line-drawing"
	FeatureLineSize    Feature = "line-size"
	FeatureScrollRgn   Feature = "scroll-region"
	FeatureInsDel      Feature = "insert-delete"
	FeatureUTF8        Feature = "utf-8"
	FeatureAlign       Feature = "alignment"
	FeatureNational    Feature = "national-charsets"
	// FeatureLabels is programmable soft key labels on the screen
	// (terminfo pln and smln).
	FeatureLabels Feature = "soft-labels"
)

// Features lists every feature, for documentation and tests.
var Features = []Feature{
	FeatureColor8, FeatureColor16, FeatureColor256, FeatureTrueColor,
	FeatureBold, FeatureUnderline, FeatureBlink, FeatureReverse, FeatureDim, FeatureItalic,
	FeatureLineDrawing, FeatureLineSize, FeatureScrollRgn, FeatureInsDel,
	FeatureUTF8, FeatureAlign, FeatureNational, FeatureLabels,
}
