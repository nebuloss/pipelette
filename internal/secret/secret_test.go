package secret

import (
	"strings"
	"testing"
)

func TestHashVerify(t *testing.T) {
	h, err := HashIterations("correct horse", 1000)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, Scheme+"$1000$") {
		t.Fatalf("unexpected format %q", h)
	}
	if err := Check(h); err != nil {
		t.Fatal(err)
	}
	if !Verify(h, "correct horse") {
		t.Error("right password refused")
	}
	if Verify(h, "correct horsE") || Verify(h, "") {
		t.Error("wrong password accepted")
	}
}

func TestSaltDiffers(t *testing.T) {
	a, _ := HashIterations("x", 10)
	b, _ := HashIterations("x", 10)
	if a == b {
		t.Error("two hashes of the same password are identical: salt not random")
	}
}

func TestCheckRejects(t *testing.T) {
	for _, bad := range []string{
		"",
		"plain",
		"pbkdf2-sha256$0$c2FsdHNhbHQ$a2V5a2V5a2V5a2V5a2V5a2V5",
		"pbkdf2-sha256$99999999999$c2FsdHNhbHQ$a2V5a2V5a2V5a2V5a2V5a2V5",
		"pbkdf2-sha256$1000$!!$a2V5a2V5a2V5a2V5a2V5a2V5",
		"pbkdf2-sha256$1000$c2FsdHNhbHQ$short",
		"bcrypt$1000$c2FsdHNhbHQ$a2V5a2V5a2V5a2V5a2V5a2V5",
	} {
		if Check(bad) == nil {
			t.Errorf("Check(%q) accepted", bad)
		}
		if Verify(bad, "") {
			t.Errorf("Verify(%q) accepted", bad)
		}
	}
}

// RFC 7914 section 11 gives PBKDF2-HMAC-SHA256 test vectors; this checks
// the stored form is wired to that function, not to another hash.
func TestRFC7914Vector(t *testing.T) {
	salt := b64.EncodeToString([]byte("salt"))
	// P="passwd", S="salt", c=1, dkLen=64; first 32 bytes.
	key := []byte{
		0x55, 0xac, 0x04, 0x6e, 0x56, 0xe3, 0x08, 0x9f, 0xec, 0x16, 0x91, 0xc2, 0x25, 0x44, 0xb6, 0x05,
		0xf9, 0x41, 0x85, 0x21, 0x6d, 0xde, 0x04, 0x65, 0xe6, 0x8b, 0x9d, 0x57, 0xc2, 0x0d, 0xac, 0xbc,
	}
	if Check(Scheme+"$1$"+salt+"$"+b64.EncodeToString(key)) == nil {
		t.Fatal("4-byte salt accepted by the stored format")
	}
	p := parsed{iterations: 1, salt: []byte("salt"), key: key}
	if !verifyParsed(p, "passwd") {
		t.Error("RFC 7914 vector does not match")
	}
}
