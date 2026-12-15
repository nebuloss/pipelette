package scs

import "testing"

// FuzzDecode: any byte stream decodes or fails, without a panic.
func FuzzDecode(f *testing.F) {
	f.Add((&Writer{}).Text("HELLO").NL().Bytes())
	f.Add([]byte{PP, AHPP, 0, 0xC1})
	f.Add([]byte{TRN, 2, 0xC1, 0xC2, PP, AVPP, 3, FF})
	f.Fuzz(func(t *testing.T, b []byte) {
		Decode(b)
	})
}
