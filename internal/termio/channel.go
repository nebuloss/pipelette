package termio

import "context"

// Channel is a block terminal's record channel (docs/ARCHITECTURE.md,
// "Terminal types and device binding"): whole records both ways, one
// screen written, one key's data read, as the device's data stream has
// them. The wire adds and strips its own framing (telnet's IAC EOR, the
// TN3270E header) and answers what is its own (TN3270E responses); the
// device (form/ibm3270, form/ibm5250) knows nothing of it.
type Channel interface {
	// ReadRecord returns the next record the terminal sent; an error
	// when the session ends, ctx.Err() when ctx is done.
	ReadRecord(ctx context.Context) ([]byte, error)
	// WriteRecord sends one record.
	WriteRecord(rec []byte) error
	// Wire is what the device is told of the wire under it. It is
	// asked again whenever the device describes itself (its facts).
	Wire() Wire
}

// Wire describes a record channel to its device.
type Wire struct {
	// Type is the terminal type agreed on the wire: TN3270E's device
	// type, else the type the terminal announced. It is an entry of
	// term.Profiles, whose block facts choose the device.
	Type string
	// Facts are the wire's own lines for the device's Terminal panel,
	// by the variable panels name them (3270: MODE, FUNCS, LU).
	Facts map[string]string
	// Settings are the server's settings for the device, by name:
	// "code_page" (an EBCDIC code page, package ibm/ebcdic),
	// "ind_file" (the 3270 file transfer: auto, dft or cut).
	Settings map[string]string
}
