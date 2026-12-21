package ibm3270

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"os"
	"strings"
	"testing"
)

type traceRec struct {
	host bool
	b    []byte
}

func readTrace(t *testing.T, name string) []traceRec {
	t.Helper()
	f, err := os.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []traceRec
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if line == "" || line[0] == '#' {
			continue
		}
		dir, h, _ := strings.Cut(line, " ")
		b, err := hex.DecodeString(h)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, traceRec{host: dir == "<", b: b})
	}
	return out
}

// A VM/CMS host's CUT upload (x3270's ft_cut.trc): our frames are the
// host's byte for byte, and the terminal's answers pass the checks and
// decode to the file sent.
func TestCutTrace(t *testing.T) {
	recs := readTrace(t, "testdata/ft_cut.hex")
	if got := cutControlFrame(0, ccStart, " "); !bytes.Equal(got, recs[0].b) {
		t.Fatalf("start frame\n got % x\nwant % x", got, recs[0].b)
	}
	if r := parseCutReply(recs[1].b); r.aid != AIDEnter {
		t.Fatalf("start acknowledged with %s", AIDName(r.aid))
	}
	var data []byte
	q, seq, eof := -1, 1, false
	for i := 2; i+1 < len(recs) && !eof; i += 2 {
		if got := cutRequestFrame(frRequest, seq); !bytes.Equal(got, recs[i].b) {
			t.Fatalf("data request %d\n got % x\nwant % x", seq, got, recs[i].b)
		}
		r := parseCutReply(recs[i+1].b)
		text, err := r.upload(seq)
		if err != nil || r.aid != AIDEnter {
			t.Fatalf("answer %d (%s): %v", seq, AIDName(r.aid), err)
		}
		if bytes.Equal(text, cutEOF) {
			eof = true
		} else {
			var b []byte
			b, q, err = cutDecode(text, q)
			if err != nil {
				t.Fatalf("answer %d: %v", seq, err)
			}
			data = append(data, b...)
		}
		seq++
	}
	if !eof {
		t.Fatal("no end of file")
	}
	// 19580 bytes with LF, sent with CRLF.
	if len(data) != 19925 || bytes.Count(data, []byte("\r\n")) != 345 {
		t.Errorf("%d bytes, %d CRLF", len(data), bytes.Count(data, []byte("\r\n")))
	}
	if !bytes.HasPrefix(data, []byte("20191212.215716.957 Trace started\r\n Version: c3270 v4.0alpha1")) ||
		!bytes.HasSuffix(data, []byte("20191212.215719.464 Trace stopped\r\n")) {
		t.Errorf("decoded %q ... %q", data[:60], data[len(data)-40:])
	}
	done := recs[len(recs)-2].b
	if got := cutControlFrame(seq, ccComplete, "TRANS04 - File transfer complete with records segmented"); !bytes.Equal(got, done) {
		t.Errorf("complete frame\n got % x\nwant % x", got, done)
	}
}

// Every byte value goes through the quadrants and back, in frames that
// each read alone; NUL is '*' 'A'.
func TestCutCoding(t *testing.T) {
	var all []byte
	for i := 0; i < 30; i++ {
		for b := 0; b < 256; b++ {
			all = append(all, byte(b))
		}
	}
	frames := cutEncode(all, cutDataMax)
	if len(frames) < 2 {
		t.Fatalf("%d frames", len(frames))
	}
	var back []byte
	q := -1
	for i, f := range frames {
		if len(f) > cutDataMax || cutSel[f[0]] == 0 {
			t.Fatalf("frame %d: %d characters, first %02X", i, len(f), f[0])
		}
		for _, c := range f {
			if c < 0x40 || c == 0xFF {
				t.Fatalf("frame %d: character %02X is not printable", i, c)
			}
		}
		alone, _, err := cutDecode(f, -1)
		if err != nil {
			t.Fatalf("frame %d: %v", i, err)
		}
		b, nq, err := cutDecode(f, q)
		if err != nil || !bytes.Equal(b, alone) {
			t.Fatalf("frame %d in sequence: %v", i, err)
		}
		q, back = nq, append(back, b...)
	}
	if !bytes.Equal(back, all) {
		t.Fatal("round trip differs")
	}
	if got := cutEncode([]byte{0}, 10)[0]; !bytes.Equal(got, []byte{0x5C, 0xC1}) {
		t.Errorf("NUL: % x", got)
	}
	if got := cutEncode([]byte("Hi"), 10)[0]; !bytes.Equal(got, []byte{0x7E, 0xC8, 0x89}) {
		t.Errorf("Hi: % x", got)
	}
	// The end of file never decodes.
	if _, _, err := cutDecode(cutEOF, -1); err == nil {
		t.Error("the end of file decoded as data")
	}
}

func TestCutSix(t *testing.T) {
	// From the trace: frame 1 is 'b', a full answer is 1912 = ",Y".
	if cutSix(1) != 0x82 || cutSix(1912>>6) != 0x6B || cutSix(1912) != 0xE8 {
		t.Errorf("% x % x % x", cutSix(1), cutSix(1912>>6), cutSix(1912))
	}
	for v := 0; v < 64; v++ {
		if got, ok := cutUnsix(cutSix(v)); !ok || got != v {
			t.Errorf("%d: %d %v", v, got, ok)
		}
	}
	if _, ok := cutUnsix(0x40); ok {
		t.Error("a space read as a number")
	}
}
