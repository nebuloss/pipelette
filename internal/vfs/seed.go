package vfs

import (
	"fmt"
	"strings"
	"time"
)

// Readme is the content of /README.txt in the seeded tree.
const Readme = `pipelette test file system
==========================

Everything here lives in memory. Your changes are private to this session
and vanish when it ends. Nothing on the server's disk can be reached.

/empty                  a 0-byte file
/one-byte               a 1-byte file ("x")
/lines.txt              1000 numbered lines
/crlf.txt               lines ending with CR LF
/no-final-newline.txt   last line without a newline
/big/                   large generated files (read-only)
/unicode/               non-ASCII file names and contents
/names/                 awkward file names (spaces, quotes, very long)
/deep/                  a 16-level deep directory
/readonly/              a directory you cannot write into
/upload/                a writable directory for your uploads
`

// Sizes of the generated files.
const (
	BigTextSize   = 100 << 20
	BigBinarySize = 10 << 20
)

// TextPattern fills p with the content of the large text file at off:
// lines "pipelette 0000000000\n" numbered by their starting offset, so
// any corruption is visible and the offset readable.
func TextPattern(off int64, p []byte) {
	const width = 21
	var line [width]byte
	copy(line[:], "pipelette ")
	line[width-1] = '\n'
	cur := int64(-1)
	for i := range p {
		pos := off + int64(i)
		if n := pos / width; n != cur {
			cur = n
			v := n * width
			for j := width - 2; j >= 10; j-- {
				line[j] = '0' + byte(v%10)
				v /= 10
			}
		}
		p[i] = line[pos%width]
	}
}

// BinaryPattern fills p with bytes 0..255 repeated, shifted by the
// block index, so every byte value appears and blocks differ.
func BinaryPattern(off int64, p []byte) {
	for i := range p {
		pos := off + int64(i)
		p[i] = byte(pos + pos/256)
	}
}

// Seed returns the standard test tree.
func Seed() *FS {
	f := New(0)
	stamp := time.Date(1978, 8, 1, 12, 0, 0, 0, time.UTC) // the VT100's year
	must := func(err error) {
		if err != nil {
			panic(err)
		}
	}
	write := func(p, s string) { must(f.WriteFile(p, []byte(s), 0o644)) }
	mkdir := func(p string) { must(f.Mkdir(p, 0o755)) }

	write("/README.txt", Readme)
	write("/empty", "")
	write("/one-byte", "x")
	var lines strings.Builder
	for i := 1; i <= 1000; i++ {
		fmt.Fprintf(&lines, "%04d the quick brown fox jumps over the lazy dog\n", i)
	}
	write("/lines.txt", lines.String())
	write("/crlf.txt", "first line\r\nsecond line\r\nthird line\r\n")
	write("/no-final-newline.txt", "the last line has no newline")

	mkdir("/big")
	must(f.AddGenerated("/big/100MiB.txt", BigTextSize, TextPattern))
	must(f.AddGenerated("/big/10MiB.bin", BigBinarySize, BinaryPattern))

	mkdir("/unicode")
	write("/unicode/日本語.txt", "日本語のテキスト (wide characters)\n")
	write("/unicode/Ελληνικά.txt", "Καλημέρα κόσμε\n")
	write("/unicode/émoji-😀.txt", "😀 🎉 👍🏽 🇫🇷 (emoji, modifiers, flags)\n")
	write("/unicode/combining-é.txt", "e\u0301 a\u0300 o\u0302 (combining marks)\n")
	write("/unicode/rtl-עברית.txt", "שלום עולם, مرحبا بالعالم (right to left)\n")

	mkdir("/names")
	write("/names/with spaces.txt", "spaces\n")
	write("/names/it's quoted.txt", "single quote\n")
	write(`/names/"double".txt`, "double quotes\n")
	write("/names/back\\slash.txt", "backslash\n")
	write("/names/.hidden", "hidden file\n")
	write("/names/-starts-with-dash", "dash\n")
	write("/names/"+strings.Repeat("long", 60)+".txt", "a 244-character name\n")

	dir := "/deep"
	mkdir(dir)
	for i := 1; i <= 16; i++ {
		dir = fmt.Sprintf("%s/%d", dir, i)
		mkdir(dir)
	}
	write(dir+"/bottom.txt", "you reached the bottom\n")

	mkdir("/readonly")
	write("/readonly/locked.txt", "read-only file in a read-only directory\n")
	must(f.Chmod("/readonly/locked.txt", 0o444))
	must(f.Chmod("/readonly", 0o555))
	mkdir("/upload")

	// Fix every time stamp so listings are stable.
	var walk func(n *node)
	walk = func(n *node) {
		n.mod = stamp
		for _, c := range n.children {
			walk(c)
		}
	}
	walk(f.root)
	f.used = 0
	return f
}
