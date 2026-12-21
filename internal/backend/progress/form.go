package progress

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// formDef is an entry form, res/data/forms/<id>.json: a frame of
// fill-in fields with side labels.
type formDef struct {
	ID     string     `json:"-"`
	Title  string     `json:"title"`
	Fields []fieldDef `json:"fields"`
}

// fieldDef is one fill-in field.
type fieldDef struct {
	Name    string `json:"name"`
	Label   string `json:"label"`
	Type    string `json:"type"` // character, integer, decimal, date, logical
	Format  string `json:"format"`
	Help    string `json:"help"`
	Initial string `json:"initial"`
	// Validation, checked on GO (the VALIDATE phrase's place).
	Mandatory bool   `json:"mandatory"`
	Upper     bool   `json:"upper"`    // CAPS: typed letters in upper case
	After     string `json:"after"`    // a date field this date must follow
	Positive  bool   `json:"positive"` // a number greater than zero
	Lookup    string `json:"lookup"`   // "stock": a product code of the stock
}

var kinds = map[string]kind{"character": kChar, "integer": kInt, "decimal": kDec, "date": kDate, "logical": kLogical}

func parseForm(id string, b []byte) (*formDef, error) {
	var d formDef
	if err := strictJSON(b, &d); err != nil {
		return nil, fmt.Errorf("form %s: %w", id, err)
	}
	d.ID = id
	names := map[string]bool{}
	for _, fd := range d.Fields {
		k, ok := kinds[fd.Type]
		if !ok {
			return nil, fmt.Errorf("form %s: field %s: type %q", id, fd.Name, fd.Type)
		}
		f, err := parseFormat(fd.Format, k)
		if err != nil {
			return nil, fmt.Errorf("form %s: field %s: %w", id, fd.Name, err)
		}
		if fd.Initial != "" {
			if _, err := f.parse(fd.Initial, numFmt{group: ',', point: '.', dateOrder: "dmy"}); err != nil {
				return nil, fmt.Errorf("form %s: field %s: initial %q: %w", id, fd.Name, fd.Initial, err)
			}
		}
		if fd.After != "" && !names[fd.After] {
			return nil, fmt.Errorf("form %s: field %s: after %q: no such field before it", id, fd.Name, fd.After)
		}
		names[fd.Name] = true
	}
	return &d, nil
}

// field is a fill-in field on the screen.
type field struct {
	def     fieldDef
	f       format
	val     value
	initial value
	buf     []rune // the text being edited, while the field has focus
	row     int
	col     int
}

// entry runs an entry form (an UPDATE in a REPEAT block): GO validates
// and hands the record to save, END-ERROR undoes what was typed, or
// leaves when nothing was.
type entry struct {
	u       *ui
	def     *formDef
	fields  []*field
	cur     int
	pos     int
	changed bool
	top     int
	left    int
	height  int
	wid     int
	// save gets the validated record; it returns false to stay on it.
	save func(e *entry) (bool, error)
}

func newEntry(u *ui, def *formDef) *entry {
	e := &entry{u: u, def: def}
	for _, fd := range def.Fields {
		f, _ := parseFormat(fd.Format, kinds[fd.Type])
		fl := &field{def: fd, f: f}
		if fd.Initial != "" {
			fl.initial, _ = f.parse(fd.Initial, numFmt{group: ',', point: '.', dateOrder: "dmy"})
		} else {
			fl.initial = blank(f)
		}
		fl.val = fl.initial
		e.fields = append(e.fields, fl)
	}
	return e
}

// blank is the value of a field without INITIAL: "" for CHARACTER, 0
// for numbers, unknown for the others.
func blank(f format) value {
	switch f.kind {
	case kChar, kInt, kDec:
		return value{}
	}
	return value{Unknown: true}
}

func (e *entry) layout() {
	labelW, fieldW := 0, 0
	for _, f := range e.fields {
		labelW = max(labelW, width(f.def.Label))
		fieldW = max(fieldW, f.f.width)
	}
	e.wid = min(e.u.cols-2, labelW+2+fieldW+4)
	e.height = min(e.u.frameBottom()-1, len(e.fields)+4)
	e.top, e.left = 2, max(0, (e.u.cols-e.wid)/2)
	for i, f := range e.fields {
		f.row = e.top + 2 + i
		f.col = e.left + 2 + labelW + 2
	}
}

// fieldText is what a field shows: the text being edited when it has
// focus, else its value in its format.
func (e *entry) fieldText(i int) string {
	f := e.fields[i]
	if i == e.cur && f.buf != nil {
		return pad(string(f.buf), f.f.width)
	}
	return f.f.display(f.val, e.u.nf())
}

func (e *entry) draw() error {
	u := e.u
	e.layout()
	if err := u.clear(e.def.Title); err != nil {
		return err
	}
	if err := u.box(e.top, e.left, e.height, e.wid, e.def.Title); err != nil {
		return err
	}
	labelW := 0
	for _, f := range e.fields {
		labelW = max(labelW, width(f.def.Label))
	}
	for i, f := range e.fields {
		if f.row >= e.top+e.height-1 {
			break
		}
		// Side labels, colon aligned.
		lab := strings.Repeat(" ", labelW-width(f.def.Label)) + f.def.Label + ":"
		if err := u.put(f.row, e.left+2, lab, colorNormal); err != nil {
			return err
		}
		if err := e.drawField(i); err != nil {
			return err
		}
	}
	return nil
}

func (e *entry) drawField(i int) error {
	f := e.fields[i]
	if f.row >= e.top+e.height-1 {
		return nil
	}
	return e.u.put(f.row, f.col, clip(e.fieldText(i), e.u.cols-f.col-1), e.u.colorInput())
}

// focus gives the field the cursor: its text becomes editable.
func (e *entry) focus(i int) error {
	e.cur = i
	f := e.fields[i]
	f.buf = e.editText(f)
	e.pos = 0
	if f.f.kind == kDate {
		e.pos = e.nextEditable(0)
	}
	help := f.def.Help
	if help == "" {
		help = e.u.inputStatus()
	}
	if err := e.u.setStatus(help); err != nil {
		return err
	}
	return e.drawField(i)
}

// editText is a value as the user edits it: a number without its
// padding, a date in its layout.
func (e *entry) editText(f *field) []rune {
	if f.f.kind == kDate && f.val.Unknown {
		return f.f.template()
	}
	s := f.f.display(f.val, e.u.nf())
	if f.f.kind == kDate {
		return []rune(s)
	}
	return []rune(strings.TrimSpace(s))
}

// leave checks what was typed in the current field against its format;
// an error stays in the field with a message.
func (e *entry) leave() (bool, error) {
	f := e.fields[e.cur]
	if f.buf == nil {
		return true, nil
	}
	v, err := f.f.parse(string(f.buf), e.u.nf())
	if err != nil {
		return false, e.refuse(e.formatError(f, err))
	}
	if f.def.Upper {
		v.Str = strings.ToUpper(v.Str)
	}
	f.val = v
	f.buf = nil
	return true, e.drawField(e.cur)
}

func (e *entry) formatError(f *field, err error) string {
	switch {
	case errors.Is(err, errNumChar):
		return msg("err.numeric")
	case errors.Is(err, errTooLarge):
		return msg("err.too-large", "format", f.f.src)
	case errors.Is(err, errDate):
		return msg("err.date")
	case errors.Is(err, errLogical):
		return msg("err.logical", "yes", f.f.yes, "no", f.f.no)
	}
	return err.Error()
}

func (e *entry) refuse(text string) error {
	if err := e.u.bell(); err != nil {
		return err
	}
	return e.u.message(text)
}

// validate checks the record before GO saves it; it returns the field
// in error, or -1.
func (e *entry) validate() (int, string) {
	byName := map[string]*field{}
	for _, f := range e.fields {
		byName[f.def.Name] = f
	}
	for i, f := range e.fields {
		d, v := f.def, f.val
		switch {
		case d.Mandatory && (v.Unknown || (f.f.kind == kChar && strings.TrimSpace(v.Str) == "")):
			return i, msg("err.mandatory", "label", d.Label)
		case d.Positive && !v.Unknown && v.Num <= 0:
			return i, msg("err.positive", "label", d.Label)
		case d.After != "" && !v.Unknown && !byName[d.After].val.Unknown && !v.Date.After(byName[d.After].val.Date):
			return i, msg("err.after", "label", d.Label, "other", byName[d.After].def.Label)
		case d.Lookup == "stock" && !v.Unknown && stockByCode(v.Str) == nil:
			return i, msg("err.lookup", "label", d.Label, "value", v.Str)
		}
	}
	return -1, ""
}

// reset puts the initial values back (UNDO).
func (e *entry) reset() {
	for _, f := range e.fields {
		f.val = f.initial
		f.buf = nil
	}
	e.changed = false
}

func (e *entry) nextEditable(p int) int {
	f := e.fields[e.cur]
	if f.f.kind != kDate {
		return p
	}
	for p < len(f.buf) && f.buf[p] == '/' {
		p++
	}
	return min(p, len(f.buf)-1)
}

func (e *entry) prevEditable(p int) int {
	f := e.fields[e.cur]
	for p > 0 && f.f.kind == kDate && f.buf[p] == '/' {
		p--
	}
	return max(p, 0)
}

// run edits the form until END-ERROR leaves it.
func (e *entry) run() error {
	u := e.u
	u.showInsert = true
	defer func() { u.showInsert = false }()
	redraw := func() error {
		if err := e.draw(); err != nil {
			return err
		}
		return e.focus(e.cur)
	}
	if err := redraw(); err != nil {
		return err
	}
	// What the form's keys do, once, in the message area: the status
	// line keeps the STATUS default.
	if err := u.message(msg("form.keys", "go", u.keys.Label("GO"), "help", u.keys.Label("HELP"),
		"end", u.keys.Label("END-ERROR"))); err != nil {
		return err
	}
	for {
		f := e.fields[e.cur]
		if err := u.cursor(f.row, f.col+min(e.pos, f.f.width-1)); err != nil {
			return err
		}
		ev, err := u.next()
		if err != nil {
			return err
		}
		if ev.resize {
			if err := redraw(); err != nil {
				return err
			}
			continue
		}
		if ev.key == nil {
			continue
		}
		k := ev.key
		if k.Fn != "" || k.Rune != 0 {
			if err := u.clearMessages(); err != nil {
				return err
			}
		}
		done, err := e.key(k, redraw)
		if err != nil || done {
			return err
		}
	}
}

// move leaves the current field for field i.
func (e *entry) move(i int) error {
	ok, err := e.leave()
	if err != nil || !ok {
		return err
	}
	return e.focus((i + len(e.fields)) % len(e.fields))
}

// key handles one key; done is true when the form is left.
func (e *entry) key(k *keyEvent, redraw func() error) (done bool, err error) {
	u := e.u
	f := e.fields[e.cur]
	switch k.Fn {
	case "GO":
		return e.goKey(redraw)
	case "RETURN":
		if e.cur == len(e.fields)-1 {
			// RETURN in the last field of the frame is GO.
			return e.goKey(redraw)
		}
		return false, e.move(e.cur + 1)
	case "TAB", "CURSOR-DOWN":
		return false, e.move(e.cur + 1)
	case "BACK-TAB", "CURSOR-UP":
		return false, e.move(e.cur - 1)
	case "END-ERROR":
		if !e.changed {
			return true, nil
		}
		// Input was typed: END-ERROR is ERROR, the block is undone and
		// retried.
		e.reset()
		e.cur = 0
		if err := redraw(); err != nil {
			return false, err
		}
		return false, u.message(msg("undo"))
	case "UNIX-END", "ENDKEY":
		return true, nil
	case "HELP":
		if err := e.help(f); err != nil {
			return false, err
		}
		return false, redraw()
	case "INSERT-MODE":
		u.insert = !u.insert
		return false, u.drawStatus()
	case "CURSOR-LEFT":
		if e.pos > 0 {
			e.pos = e.prevEditable(e.pos - 1)
		}
		return false, nil
	case "CURSOR-RIGHT":
		if e.pos < min(len(f.buf), f.f.width-1) {
			e.pos = e.nextEditable(e.pos + 1)
		}
		return false, nil
	case "HOME":
		e.pos = e.nextEditable(0)
		return false, nil
	case "END":
		e.pos = min(len(f.buf), f.f.width-1)
		if f.f.kind == kDate {
			e.pos = len(f.buf) - 1
		}
		return false, nil
	case "BACKSPACE":
		e.changed = true
		e.backspace(f)
		return false, e.drawField(e.cur)
	case "DELETE-CHARACTER":
		e.changed = true
		e.deleteChar(f)
		return false, e.drawField(e.cur)
	case "CLEAR":
		e.changed = true
		f.buf = f.f.template()
		e.pos = e.nextEditable(0)
		return false, e.drawField(e.cur)
	case "RECALL":
		f.val = f.initial
		f.buf = e.editText(f)
		e.pos = e.nextEditable(0)
		return false, e.drawField(e.cur)
	case "":
		if k.Rune == 0 {
			return false, u.bell()
		}
		if !f.f.accepts(k.Rune, u.nf()) {
			return false, e.refuse(msg("err.char", "char", string(k.Rune), "label", f.def.Label))
		}
		e.changed = true
		e.typeRune(f, k.Rune)
		return false, e.drawField(e.cur)
	}
	return false, u.bell()
}

func (e *entry) goKey(redraw func() error) (bool, error) {
	ok, err := e.leave()
	if err != nil || !ok {
		return false, err
	}
	if i, text := e.validate(); i >= 0 {
		if err := e.focus(i); err != nil {
			return false, err
		}
		return false, e.refuse(text)
	}
	stay, err := e.save(e)
	if err != nil {
		return false, err
	}
	if !stay {
		e.reset()
		e.cur = 0
	}
	keep := e.u.msgs
	if err := redraw(); err != nil {
		return false, err
	}
	e.u.msgs = keep
	return false, e.u.drawMessages()
}

func (e *entry) typeRune(f *field, r rune) {
	if f.def.Upper {
		r = []rune(strings.ToUpper(string(r)))[0]
	}
	w := f.f.width
	if f.f.kind == kLogical && e.pos == 0 {
		// A letter that begins one of the labels gives that label.
		for _, l := range []string{f.f.yes, f.f.no} {
			if strings.HasPrefix(strings.ToLower(l), strings.ToLower(string(r))) {
				f.buf = []rune(l)
				return
			}
		}
	}
	switch {
	case f.f.kind == kDate:
		f.buf[e.pos] = r
		e.pos = e.nextEditable(min(e.pos+1, len(f.buf)-1))
		return
	case e.u.insert:
		if len(f.buf) >= w {
			_ = e.u.bell()
			return
		}
		f.buf = append(f.buf[:e.pos], append([]rune{r}, f.buf[e.pos:]...)...)
	case e.pos < len(f.buf):
		f.buf[e.pos] = r
	case len(f.buf) < w:
		f.buf = append(f.buf, r)
	}
	e.pos = min(e.pos+1, w-1)
}

func (e *entry) backspace(f *field) {
	if e.pos == 0 {
		return
	}
	if f.f.kind == kDate {
		p := e.prevEditable(e.pos - 1)
		if f.buf[p] != '/' {
			f.buf[p] = ' '
		}
		e.pos = p
		return
	}
	if e.pos > len(f.buf) {
		e.pos = len(f.buf)
	}
	if e.pos == len(f.buf)-1 && e.pos == f.f.width-1 && len(f.buf) == f.f.width {
		// At the last cell of a full field the cursor sits on the last
		// character: delete it.
		f.buf = f.buf[:e.pos]
		return
	}
	f.buf = append(f.buf[:e.pos-1], f.buf[e.pos:]...)
	e.pos--
}

func (e *entry) deleteChar(f *field) {
	if f.f.kind == kDate {
		f.buf[e.pos] = ' '
		return
	}
	if e.pos < len(f.buf) {
		f.buf = append(f.buf[:e.pos], f.buf[e.pos+1:]...)
	}
}

// help is what the HELP key shows for a field: its label, format and
// help text (an application's help procedure, applhelp.p, has this
// place).
func (e *entry) help(f *field) error {
	text := msg("help.field", "label", f.def.Label, "format", f.f.src, "type", f.def.Type, "help", f.def.Help,
		"go", e.u.keys.Label("GO"), "end", e.u.keys.Label("END-ERROR"))
	_, err := e.u.alert("information", msg("help.title"), text, []string{"button.ok"}, 0, func() error {
		return e.draw()
	})
	return err
}

// strictJSON decodes refusing unknown fields.
func strictJSON(b []byte, v any) error {
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}
