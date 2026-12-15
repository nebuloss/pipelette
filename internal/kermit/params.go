package kermit

import "time"

// The Send-Init exchange (manual, 6.7 "Initial connection"; the CAPAS,
// WINDO, MAXLX1 and MAXLX2 fields from the extensions).

// Capability bits of the first CAPAS field (before tochar). Bit 0 says
// another CAPAS field follows.
const (
	capMore   = 1
	capLong   = 2
	capWindow = 4
	capAttrs  = 8
)

// sinit is the content of a Send-Init (S) packet or its ACK.
type sinit struct {
	maxl  int  // MAXL: longest normal packet this side receives
	time  int  // TIME: seconds the other side should wait for it
	npad  int  // NPAD: padding characters this side wants before a packet
	padc  byte // PADC: the padding character
	eol   byte // EOL: what ends a packet sent to this side
	qctl  byte // QCTL: the control prefix this side uses
	qbin  byte // QBIN: 'Y', 'N' or the 8th-bit prefix wanted
	chkt  byte // CHKT: '1', '2' or '3'
	rept  byte // REPT: repeat prefix, ' ' for none
	capas int  // first CAPAS field
	windo int  // WINDO: window size
	maxlx int  // MAXLX1 * 95 + MAXLX2: longest extended packet received
}

// defaults are the values of fields absent or blank (manual, table 6-1).
func defaults() sinit {
	return sinit{maxl: 80, time: 5, npad: 0, padc: 0, eol: '\r', qctl: '#', qbin: 'N', chkt: '1', rept: ' ', windo: 1, maxlx: 500}
}

// parseInit reads a Send-Init data field; missing and blank fields keep
// their default.
func parseInit(d []byte) sinit {
	s := defaults()
	field := func(i int) (byte, bool) {
		if i < len(d) && d[i] != ' ' {
			return d[i], true
		}
		return 0, false
	}
	if c, ok := field(0); ok && unchar(c) >= 10 {
		s.maxl = min(unchar(c), maxShort)
	}
	if c, ok := field(1); ok {
		s.time = unchar(c)
	}
	if c, ok := field(2); ok {
		s.npad = max(unchar(c), 0)
	}
	if 3 < len(d) {
		s.padc = ctl(d[3])
	}
	if c, ok := field(4); ok && unchar(c) > 0 && unchar(c) < 32 {
		s.eol = byte(unchar(c))
	}
	if c, ok := field(5); ok && c > 32 && c < 127 {
		s.qctl = c
	}
	if c, ok := field(6); ok {
		s.qbin = c
	}
	if c, ok := field(7); ok {
		s.chkt = c
	}
	if c, ok := field(8); ok {
		s.rept = c
	}
	i := 9
	if i < len(d) {
		s.capas = max(unchar(d[i]), 0)
	}
	for i < len(d) && unchar(d[i])&capMore != 0 {
		i++ // further CAPAS fields: nothing in them is used
	}
	i++
	if c, ok := field(i); ok {
		s.windo = unchar(c)
	}
	if i+2 < len(d) {
		x1, x2 := unchar(d[i+1]), unchar(d[i+2])
		if x := x1*95 + x2; x1 >= 0 && x2 >= 0 && x > 0 {
			s.maxlx = x
		}
	}
	return s
}

// encode makes the data field.
func (s sinit) encode() []byte {
	return []byte{
		tochar(s.maxl), tochar(s.time), tochar(s.npad), ctl(s.padc), tochar(int(s.eol)),
		s.qctl, s.qbin, s.chkt, s.rept, tochar(s.capas), tochar(s.windo),
		tochar(s.maxlx / 95), tochar(s.maxlx % 95),
	}
}

// validPrefix tells whether c may be an 8th-bit or repeat prefix
// (ASCII 33-62 or 96-126).
func validPrefix(c byte) bool { return (c >= 33 && c <= 62) || (c >= 96 && c <= 126) }

// ours is what this side offers as the sender of the S packet.
func ours(cfg *Config) sinit {
	return sinit{
		maxl: maxShort, time: cfg.timeSeconds(), eol: '\r', qctl: '#', qbin: 'Y',
		chkt: byte('0' + cfg.blockCheck()), rept: '~', capas: capLong | capAttrs, windo: 1, maxlx: MaxLong,
	}
}

// reply is this side's ACK to the other side's S packet: it agrees to
// what it can.
func reply(cfg *Config, them sinit) sinit {
	me := ours(cfg)
	switch {
	case validPrefix(them.qbin):
		me.qbin = 'Y'
	default:
		me.qbin = 'N' // 8 bits go through as they are
	}
	if them.chkt >= '1' && them.chkt <= '3' {
		me.chkt = them.chkt
	} else {
		me.chkt = '1'
	}
	if validPrefix(them.rept) && them.rept != me.qctl && them.rept != them.qctl && them.rept != them.qbin {
		me.rept = them.rept
	} else {
		me.rept = ' '
	}
	return me
}

// agreed is the outcome of the exchange, from this side's view.
type agreed struct {
	send  codec // how this side encodes (its own QCTL)
	recv  codec // how it decodes (the other side's QCTL)
	check int   // block check type for every packet after the exchange
	long  bool
	attrs bool
	maxl  int // longest normal packet the other side takes
	maxlx int // longest extended packet it takes, when long
	npad  int
	padc  byte
	eol   byte
	time  time.Duration // how long the other side wants to be waited for
}

// negotiate combines this side's Send-Init fields and the other side's.
func negotiate(me, them sinit) agreed {
	a := agreed{maxl: them.maxl, npad: them.npad, padc: them.padc, eol: them.eol}
	if them.time > 0 {
		a.time = time.Duration(them.time) * time.Second
	}
	var qbin byte
	switch {
	case validPrefix(me.qbin) && (them.qbin == 'Y' || them.qbin == me.qbin):
		qbin = me.qbin
	case validPrefix(them.qbin) && (me.qbin == 'Y' || me.qbin == them.qbin):
		qbin = them.qbin
	}
	var rept byte
	if me.rept == them.rept && validPrefix(me.rept) {
		rept = me.rept
	}
	a.check = 1
	if me.chkt == them.chkt && me.chkt >= '1' && me.chkt <= '3' {
		a.check = int(me.chkt - '0')
	}
	a.long = me.capas&them.capas&capLong != 0
	a.attrs = me.capas&them.capas&capAttrs != 0
	if a.long {
		a.maxlx = min(max(them.maxlx, maxShort), MaxLong)
	}
	a.send = codec{qctl: me.qctl, qbin: qbin, rept: rept}
	a.recv = codec{qctl: them.qctl, qbin: qbin, rept: rept}
	return a
}

// dataRoom is the most data characters a packet to the other side may
// carry. MAXL and MAXLX are read conservatively (as counting the whole
// packet) so that every reading of the field fits.
func (a agreed) dataRoom() int {
	if a.long && a.maxlx > maxShort {
		return a.maxlx - 7 - checkLen(a.check)
	}
	return a.maxl - 3 - checkLen(a.check)
}
