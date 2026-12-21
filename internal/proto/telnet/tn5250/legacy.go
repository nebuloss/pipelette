package tn5250

import "github.com/nebuloss/pipelette/internal/form/ibm5250"

// The 5250 data stream moved to form/ibm5250 (the device). These names
// stay for the web terminal's tests (admin/termclient), until they use
// form/ibm5250 themselves; nothing else should.

type (
	Header    = ibm5250.Header
	Stream    = ibm5250.Stream
	FieldData = ibm5250.FieldData
)

var (
	Record     = ibm5250.Record
	Unwrap     = ibm5250.Unwrap
	ParseInput = ibm5250.ParseInput
	Query      = ibm5250.Query
)

const (
	AIDEnter      = ibm5250.AIDEnter
	AIDF3         = ibm5250.AIDF3
	AIDQuery      = ibm5250.AIDQuery
	AttrBlue      = ibm5250.AttrBlue
	AttrGreen     = ibm5250.AttrGreen
	AttrHidden    = ibm5250.AttrHidden
	AttrPink      = ibm5250.AttrPink
	AttrRed       = ibm5250.AttrRed
	AttrReverse   = ibm5250.AttrReverse
	AttrUnderline = ibm5250.AttrUnderline
	AttrWhite     = ibm5250.AttrWhite
	AttrYellow    = ibm5250.AttrYellow
	FFWBypass     = ibm5250.FFWBypass
	FFWInput      = ibm5250.FFWInput
	FFWMDT        = ibm5250.FFWMDT
	FFWNumeric    = ibm5250.FFWNumeric
	FlagATN       = ibm5250.FlagATN
	FlagSRQ       = ibm5250.FlagSRQ
	OpCancel      = ibm5250.OpCancel
	OpMsgOn       = ibm5250.OpMsgOn
	OpNoOp        = ibm5250.OpNoOp
	OpOutput      = ibm5250.OpOutput
	OpPutGet      = ibm5250.OpPutGet
	OpReadImmed   = ibm5250.OpReadImmed
	OpReadScr     = ibm5250.OpReadScr
	OpRestore     = ibm5250.OpRestore
	OpSave        = ibm5250.OpSave
)
