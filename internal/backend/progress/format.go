package progress

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// kind is an ABL data type a format displays.
type kind int

const (
	kChar kind = iota
	kInt
	kDec
	kDate
	kLogical
)

// format is an ABL display format (ABL Reference, "FORMAT phrase"):
// x(n) for CHARACTER, >>>,>>9 for INTEGER, ->>,>>9.99 for DECIMAL,
// 99/99/9999 for DATE, yes/no labels for LOGICAL.
type format struct {
	src   string
	kind  kind
	width int
	// Numbers: the integer part's pattern ('>' a digit or a space, '9'
	// a digit, ',' a group separator), the decimals, a leading '-'.
	intPat   string
	decimals int
	sign     bool
	// Dates: the year's digits (2 or 4).
	yearDigits int
	// Logicals.
	yes, no string
}

var errFormat = errors.New("bad format")

func parseFormat(src string, k kind) (format, error) {
	f := format{src: src, kind: k}
	switch k {
	case kChar:
		n := 0
		switch {
		case strings.HasPrefix(strings.ToLower(src), "x(") && strings.HasSuffix(src, ")"):
			v, err := strconv.Atoi(src[2 : len(src)-1])
			if err != nil || v <= 0 {
				return f, fmt.Errorf("%w: %s", errFormat, src)
			}
			n = v
		case strings.Trim(strings.ToLower(src), "x") == "":
			n = len(src)
		default:
			return f, fmt.Errorf("%w: %s", errFormat, src)
		}
		f.width = n
	case kInt, kDec:
		p := src
		if strings.HasPrefix(p, "-") {
			f.sign = true
			p = p[1:]
		}
		ip, dp, hasDot := strings.Cut(p, ".")
		if strings.Trim(ip, ">9,") != "" || ip == "" || strings.Trim(dp, "9") != "" {
			return f, fmt.Errorf("%w: %s", errFormat, src)
		}
		if hasDot && (k == kInt || dp == "") {
			return f, fmt.Errorf("%w: %s", errFormat, src)
		}
		f.intPat, f.decimals = ip, len(dp)
		f.width = len(src)
	case kDate:
		switch src {
		case "99/99/9999":
			f.yearDigits = 4
		case "99/99/99":
			f.yearDigits = 2
		default:
			return f, fmt.Errorf("%w: %s", errFormat, src)
		}
		f.width = len(src)
	case kLogical:
		y, n, ok := strings.Cut(src, "/")
		if !ok || y == "" || n == "" || strings.EqualFold(y, n) {
			return f, fmt.Errorf("%w: %s", errFormat, src)
		}
		f.yes, f.no = y, n
		f.width = max(width(y), width(n))
	}
	return f, nil
}

// numFmt are the numeric and date conventions of the session (the
// client's -E and -d startup parameters).
type numFmt struct {
	group, point rune   // ',' '.' (American) or '.' ',' (European, -E)
	dateOrder    string // "dmy" or "mdy" (-d)
}

// value is a field's value: Unknown is the ABL unknown value (?), shown
// blank.
type value struct {
	Unknown bool
	Str     string
	Num     int64 // scaled by 10^decimals
	Date    time.Time
	Bool    bool
}

func (f format) intDigits() int { return strings.Count(f.intPat, ">") + strings.Count(f.intPat, "9") }

// display is the value as the format shows it, f.width characters.
func (f format) display(v value, nf numFmt) string {
	if v.Unknown {
		return strings.Repeat(" ", f.width)
	}
	switch f.kind {
	case kChar:
		return pad(v.Str, f.width)
	case kLogical:
		s := f.no
		if v.Bool {
			s = f.yes
		}
		return pad(s, f.width)
	case kDate:
		return f.dateText(v.Date, nf)
	}
	return f.number(v.Num, nf)
}

// number lays out a scaled number in the pattern, right to left; a
// number too large for it shows as question marks, as the client does.
func (f format) number(n int64, nf numFmt) string {
	neg := n < 0
	if neg {
		n = -n
	}
	scale := pow10(f.decimals)
	ip, dp := n/scale, n%scale
	digits := strconv.FormatInt(ip, 10)
	if ip == 0 {
		digits = ""
	}
	if len(digits) > f.intDigits() || (neg && !f.sign) {
		return strings.Repeat("?", f.width)
	}
	out := make([]rune, len(f.intPat))
	d := len(digits) - 1
	for i := len(f.intPat) - 1; i >= 0; i-- {
		switch f.intPat[i] {
		case '9':
			if d >= 0 {
				out[i] = rune(digits[d])
				d--
			} else {
				out[i] = '0'
			}
		case '>':
			if d >= 0 {
				out[i] = rune(digits[d])
				d--
			} else {
				out[i] = ' '
			}
		case ',':
			if d >= 0 {
				out[i] = nf.group
			} else {
				out[i] = ' '
			}
		}
	}
	s := string(out)
	if f.decimals > 0 {
		s += string(nf.point) + fmt.Sprintf("%0*d", f.decimals, dp)
	}
	if f.sign {
		// The sign floats against the first digit.
		t := strings.TrimLeft(s, " ")
		lead := len(s) - len(t)
		sign := " "
		if neg {
			sign = "-"
		}
		s = strings.Repeat(" ", lead) + sign + t
	}
	return s
}

func pow10(n int) int64 {
	p := int64(1)
	for ; n > 0; n-- {
		p *= 10
	}
	return p
}

// dateText is a date in the session's order.
func (f format) dateText(t time.Time, nf numFmt) string {
	y := t.Year()
	ys := fmt.Sprintf("%04d", y)
	if f.yearDigits == 2 {
		ys = fmt.Sprintf("%02d", y%100)
	}
	d, m := fmt.Sprintf("%02d", t.Day()), fmt.Sprintf("%02d", int(t.Month()))
	switch nf.dateOrder {
	case "mdy":
		return m + "/" + d + "/" + ys
	}
	return d + "/" + m + "/" + ys
}

// Errors of parse, shown by the caller with its catalog's texts.
var (
	errNumChar  = errors.New("invalid character in numeric input")
	errTooLarge = errors.New("value too large for the format")
	errDate     = errors.New("invalid date")
	errLogical  = errors.New("not one of the logical labels")
)

// parse reads what was typed in a field. Blank is the unknown value,
// except for CHARACTER (an empty string) and numbers (zero).
func (f format) parse(s string, nf numFmt) (value, error) {
	t := strings.TrimSpace(s)
	switch f.kind {
	case kChar:
		return value{Str: strings.TrimRight(s, " ")}, nil
	case kLogical:
		if t == "" {
			return value{Unknown: true}, nil
		}
		low := strings.ToLower(t)
		switch {
		case strings.HasPrefix(strings.ToLower(f.yes), low):
			return value{Bool: true}, nil
		case strings.HasPrefix(strings.ToLower(f.no), low):
			return value{Bool: false}, nil
		case low == "yes" || low == "true":
			return value{Bool: true}, nil
		case low == "no" || low == "false":
			return value{Bool: false}, nil
		}
		return value{}, errLogical
	case kDate:
		return f.parseDate(s, nf)
	}
	return f.parseNumber(t, nf)
}

func (f format) parseNumber(t string, nf numFmt) (value, error) {
	if t == "" {
		return value{}, nil
	}
	neg := false
	if strings.HasPrefix(t, "-") {
		neg = true
		t = t[1:]
	} else if strings.HasSuffix(t, "-") {
		neg = true
		t = t[:len(t)-1]
	}
	if neg && !f.sign {
		return value{}, errNumChar
	}
	var ip, dp strings.Builder
	seenPoint := false
	for _, r := range t {
		switch {
		case r >= '0' && r <= '9':
			if seenPoint {
				dp.WriteRune(r)
			} else {
				ip.WriteRune(r)
			}
		case r == nf.point && f.kind == kDec && !seenPoint:
			seenPoint = true
		case r == nf.group && !seenPoint:
		default:
			return value{}, errNumChar
		}
	}
	is := strings.TrimLeft(ip.String(), "0")
	if len(is) > f.intDigits() {
		return value{}, errTooLarge
	}
	var n int64
	if is != "" {
		v, err := strconv.ParseInt(is, 10, 64)
		if err != nil {
			return value{}, errTooLarge
		}
		n = v
	}
	n *= pow10(f.decimals)
	ds := dp.String()
	// More decimals than the format: rounded, half away from zero.
	if len(ds) > f.decimals {
		round := ds[f.decimals] >= '5'
		ds = ds[:f.decimals]
		if ds != "" {
			v, _ := strconv.ParseInt(ds, 10, 64)
			n += v
		}
		if round {
			n++
		}
	} else if ds != "" {
		v, _ := strconv.ParseInt(ds, 10, 64)
		n += v * pow10(f.decimals-len(ds))
	}
	if len(strconv.FormatInt(n/pow10(f.decimals), 10)) > f.intDigits() && n/pow10(f.decimals) > 0 {
		return value{}, errTooLarge
	}
	if neg {
		n = -n
	}
	return value{Num: n}, nil
}

// parseDate reads a date typed in the format's layout ("  /  /    "
// while empty).
func (f format) parseDate(s string, nf numFmt) (value, error) {
	if strings.Trim(s, " /") == "" {
		return value{Unknown: true}, nil
	}
	parts := strings.Split(s, "/")
	if len(parts) != 3 {
		return value{}, errDate
	}
	nums := make([]int, 3)
	for i, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			return value{}, errDate
		}
		for _, r := range p {
			if !unicode.IsDigit(r) {
				return value{}, errDate
			}
		}
		nums[i], _ = strconv.Atoi(p)
	}
	var d, m, y int
	switch {
	case nf.dateOrder == "mdy":
		m, d, y = nums[0], nums[1], nums[2]
	default:
		d, m, y = nums[0], nums[1], nums[2]
	}
	if f.yearDigits == 2 {
		// -yy 1950: two-digit years from 1950 to 2049.
		if y < 50 {
			y += 2000
		} else {
			y += 1900
		}
	}
	if m < 1 || m > 12 || d < 1 || y < 1 {
		return value{}, errDate
	}
	t := time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC)
	if t.Day() != d || int(t.Month()) != m {
		return value{}, errDate
	}
	return value{Date: t}, nil
}

// accepts reports whether a typed character can go in the field; the
// client refuses others at once.
func (f format) accepts(r rune, nf numFmt) bool {
	switch f.kind {
	case kInt:
		return (r >= '0' && r <= '9') || r == nf.group || (r == '-' && f.sign)
	case kDec:
		return (r >= '0' && r <= '9') || r == nf.group || r == nf.point || (r == '-' && f.sign)
	case kDate:
		return r >= '0' && r <= '9'
	case kLogical:
		return unicode.IsLetter(r)
	}
	return unicode.IsPrint(r)
}

// template is an empty field as edited: the date's separators, else
// nothing.
func (f format) template() []rune {
	if f.kind == kDate {
		return []rune(strings.Map(func(r rune) rune {
			if r == '9' {
				return ' '
			}
			return r
		}, f.src))
	}
	return []rune{}
}
