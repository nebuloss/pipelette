package tn5250

import (
	"crypto/cipher"
	"crypto/des"
	"crypto/pbkdf2"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/binary"
	"errors"
	"strings"
	"unicode/utf16"

	"github.com/nebuloss/pipelette/internal/proto/telnet/ebcdic"
)

// Password substitutes of RFC 4777 section 5 (automatic sign-on): what a
// client sends in IBMSUBSPW instead of the password, computed from the
// user, the password, the server's seed (sent in the name of IBMRSEED)
// and the client's (the value of IBMRSEED).
//
// The primitives are the standard library's: DES (crypto/des, with
// crypto/cipher's CBC mode), SHA-1, SHA-256, SHA-512 and PBKDF2. What is
// here is the RFC's composition of them, the protocol's logic. The
// details the text leaves open are settled by its test vectors: names
// and passwords in upper-case EBCDIC (code page 037) for DES, PWSEQ = 1
// as 8 big-endian bytes, RDrSEQ = server seed + 1 as a 64-bit
// big-endian integer, and the substitute is the last block of the CBC
// encryption.

// The substitute forms, told apart by their length.
const (
	FormPlain  = "plain"         // IBMRSEED empty or zeros: the password itself
	FormDES    = "des"           // 8 bytes (RFC 4777 5.1)
	FormSHA1   = "sha1"          // 20 bytes (RFC 4777 5.2)
	FormPBKDF2 = "pbkdf2-sha512" // 64 bytes (draft-garvey-networking-rfc4777bis 5.3)
)

// pwseq is PWSEQ, "always one" on telnet, as 8 bytes.
var pwseq = []byte{0, 0, 0, 0, 0, 0, 0, 1}

// PasswordForm tells what IBMSUBSPW holds from the client seed (the
// value of IBMRSEED) and its length; "" when it fits no form.
func PasswordForm(clientSeed, sub []byte) string {
	if len(clientSeed) == 0 || (len(clientSeed) == 8 && binary.BigEndian.Uint64(clientSeed) == 0) {
		if len(sub) >= 1 && len(sub) <= 128 {
			return FormPlain
		}
		return ""
	}
	if len(clientSeed) != 8 {
		return ""
	}
	switch len(sub) {
	case 8:
		return FormDES
	case 20:
		return FormSHA1
	case 64:
		return FormPBKDF2
	}
	return ""
}

var errSeed = errors.New("tn5250: a seed is 8 bytes")

func checkSeeds(serverSeed, clientSeed []byte) error {
	if len(serverSeed) != 8 || len(clientSeed) != 8 {
		return errSeed
	}
	return nil
}

// ebcdicPadded is s in upper-case EBCDIC, padded with EBCDIC blanks
// (40) to n bytes.
func ebcdicPadded(s string, n int) []byte {
	b := ebcdic.Encode(strings.ToUpper(s))
	for len(b) < n {
		b = append(b, 0x40)
	}
	return b
}

func xor8(a, b []byte) []byte {
	out := make([]byte, 8)
	for i := range out {
		out[i] = a[i] ^ b[i]
	}
	return out
}

// desToken is steps 1 to 4 of RFC 4777 5.1 for one piece of password
// (1 to 8 characters) and the 8-byte user ID.
func desToken(pw string, uid []byte) ([]byte, error) {
	key := xor8(ebcdicPadded(pw, 8), []byte{0x55, 0x55, 0x55, 0x55, 0x55, 0x55, 0x55, 0x55})
	binary.BigEndian.PutUint64(key, binary.BigEndian.Uint64(key)<<1)
	block, err := des.NewCipher(key)
	if err != nil {
		return nil, err
	}
	token := make([]byte, 8)
	block.Encrypt(token, uid) // one block: ECB
	return token, nil
}

// DESSubstitute is RFC 4777 5.1: the 8-byte DES password substitute.
// The user ID and the password are 1 to 10 characters.
func DESSubstitute(user, password string, serverSeed, clientSeed []byte) ([]byte, error) {
	if err := checkSeeds(serverSeed, clientSeed); err != nil {
		return nil, err
	}
	if n := len(user); n < 1 || n > 10 {
		return nil, errors.New("tn5250: a DES substitute needs a user ID of 1 to 10 characters")
	}
	if n := len(password); n < 1 || n > 10 {
		return nil, errors.New("tn5250: a DES substitute needs a password of 1 to 10 characters")
	}
	// Step 4: the user ID in 8 bytes; bytes 9 and 10 folded into the
	// two high bits of bytes 1-4 and 5-8.
	id := ebcdicPadded(user, 16)
	uid := append([]byte(nil), id[:8]...)
	if len(user) > 8 {
		for i := 0; i < 8; i++ {
			from := id[8+i/4]
			uid[i] ^= (from << (2 * uint(i%4))) & 0xC0
		}
	}
	token, err := desToken(password[:min(8, len(password))], uid)
	if err != nil {
		return nil, err
	}
	if len(password) > 8 { // step 8: passwords of 9 and 10
		b, err := desToken(password[8:], uid)
		if err != nil {
			return nil, err
		}
		token = xor8(token, b)
	}
	// Steps 6 and 7.
	rdr := make([]byte, 8)
	binary.BigEndian.PutUint64(rdr, binary.BigEndian.Uint64(serverSeed)+1)
	data := make([]byte, 0, 40)
	data = append(data, rdr...)
	data = append(data, clientSeed...)
	data = append(data, xor8(id[:8], rdr)...)
	data = append(data, xor8(id[8:16], rdr)...)
	data = append(data, pwseq...)
	block, err := des.NewCipher(token)
	if err != nil {
		return nil, err
	}
	out := make([]byte, len(data))
	cipher.NewCBCEncrypter(block, make([]byte, 8)).CryptBlocks(out, data)
	return out[len(out)-8:], nil
}

// utf16be is s in UTF-16, big endian.
func utf16be(s string) []byte {
	u := utf16.Encode([]rune(s))
	b := make([]byte, 2*len(u))
	for i, c := range u {
		binary.BigEndian.PutUint16(b[2*i:], c)
	}
	return b
}

// unicodeUser is the user ID of the SHA forms: upper case, padded with
// blanks to 10 characters, in UTF-16 (20 bytes).
func unicodeUser(user string) ([]byte, error) {
	if n := len([]rune(user)); n < 1 || n > 10 {
		return nil, errors.New("tn5250: a password substitute needs a user ID of 1 to 10 characters")
	}
	u := strings.ToUpper(user)
	return utf16be(u + strings.Repeat(" ", 10-len([]rune(u)))), nil
}

func checkPassword(password string) error {
	if n := len([]rune(password)); n < 1 || n > 128 {
		return errors.New("tn5250: a password substitute needs a password of 1 to 128 characters")
	}
	return nil
}

// SHA1Substitute is RFC 4777 5.2: the 20-byte SHA-1 password
// substitute. The password keeps its case.
func SHA1Substitute(user, password string, serverSeed, clientSeed []byte) ([]byte, error) {
	if err := checkSeeds(serverSeed, clientSeed); err != nil {
		return nil, err
	}
	uid, err := unicodeUser(user)
	if err != nil {
		return nil, err
	}
	if err := checkPassword(password); err != nil {
		return nil, err
	}
	h := sha1.New()
	h.Write(uid)
	h.Write(utf16be(password))
	token := h.Sum(nil)
	h = sha1.New()
	for _, b := range [][]byte{token, serverSeed, clientSeed, uid, pwseq} {
		h.Write(b)
	}
	return h.Sum(nil), nil
}

// pbkdf2Iterations is the count draft-garvey-networking-rfc4777bis-02
// section 5.3 fixes.
const pbkdf2Iterations = 10022

// PBKDF2Salt is step 4 of draft-garvey-networking-rfc4777bis-02 5.3:
// SHA-256 of 28 bytes of UTF-16 blanks holding the user ID (first 20
// bytes) and the password's last 4 characters (last 8 bytes, or the
// whole password when shorter).
func PBKDF2Salt(user, password string) ([]byte, error) {
	uid, err := unicodeUser(user)
	if err != nil {
		return nil, err
	}
	b := utf16be(strings.Repeat(" ", 14))
	copy(b, uid)
	pw := utf16be(password)
	if len(pw) > 8 {
		pw = pw[len(pw)-8:]
	}
	copy(b[len(b)-len(pw):], pw)
	salt := sha256.Sum256(b)
	return salt[:], nil
}

// PBKDF2Token is step 5: PBKDF2 with HMAC-SHA-512 over the UTF-8
// password, 10022 iterations, 64 bytes.
func PBKDF2Token(user, password string) ([]byte, error) {
	if err := checkPassword(password); err != nil {
		return nil, err
	}
	salt, err := PBKDF2Salt(user, password)
	if err != nil {
		return nil, err
	}
	return pbkdf2.Key(sha512.New, password, salt, pbkdf2Iterations, 64)
}

// PBKDF2Substitute is draft-garvey-networking-rfc4777bis-02 5.3: the
// 64-byte SHA-512 password substitute over the PBKDF2 token.
func PBKDF2Substitute(user, password string, serverSeed, clientSeed []byte) ([]byte, error) {
	if err := checkSeeds(serverSeed, clientSeed); err != nil {
		return nil, err
	}
	token, err := PBKDF2Token(user, password)
	if err != nil {
		return nil, err
	}
	uid, _ := unicodeUser(user)
	h := sha512.New()
	for _, b := range [][]byte{token, serverSeed, clientSeed, uid, pwseq} {
		h.Write(b)
	}
	return h.Sum(nil), nil
}
