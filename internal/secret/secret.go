// Package secret stores and checks passwords.
//
// A password is kept as "pbkdf2-sha256$<iterations>$<salt>$<key>", salt
// and key in unpadded standard base64. The derivation is crypto/pbkdf2
// (RFC 8018 section 5.2) over HMAC-SHA-256 from the Go standard library;
// nothing here implements a cryptographic algorithm.
package secret

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const (
	// Scheme is the prefix of every stored password.
	Scheme = "pbkdf2-sha256"
	// DefaultIterations follows OWASP's 2023 recommendation for
	// PBKDF2-HMAC-SHA256.
	DefaultIterations = 600_000
	// MaxIterations bounds the work a configuration file can ask for.
	MaxIterations = 10_000_000
	saltLen       = 16
	keyLen        = 32
)

var b64 = base64.RawStdEncoding

// Hash returns the stored form of password with DefaultIterations.
func Hash(password string) (string, error) {
	return HashIterations(password, DefaultIterations)
}

// HashIterations is Hash with a chosen iteration count (tests use a low one).
func HashIterations(password string, iterations int) (string, error) {
	if iterations < 1 || iterations > MaxIterations {
		return "", fmt.Errorf("iterations %d out of range", iterations)
	}
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key, err := pbkdf2.Key(sha256.New, password, salt, iterations, keyLen)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s$%d$%s$%s", Scheme, iterations, b64.EncodeToString(salt), b64.EncodeToString(key)), nil
}

type parsed struct {
	iterations int
	salt, key  []byte
}

func parse(encoded string) (parsed, error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 || parts[0] != Scheme {
		return parsed{}, errors.New("not a " + Scheme + " hash (create one with `pipelette hash-password`)")
	}
	it, err := strconv.Atoi(parts[1])
	if err != nil || it < 1 || it > MaxIterations {
		return parsed{}, fmt.Errorf("invalid iteration count %q", parts[1])
	}
	salt, err := b64.DecodeString(parts[2])
	if err != nil || len(salt) < 8 {
		return parsed{}, errors.New("invalid salt")
	}
	key, err := b64.DecodeString(parts[3])
	if err != nil || len(key) < 16 {
		return parsed{}, errors.New("invalid key")
	}
	return parsed{iterations: it, salt: salt, key: key}, nil
}

// Check validates the format of a stored password.
func Check(encoded string) error {
	_, err := parse(encoded)
	return err
}

// Verify reports whether password matches the stored form. The final
// comparison is constant time.
func Verify(encoded, password string) bool {
	p, err := parse(encoded)
	if err != nil {
		return false
	}
	return verifyParsed(p, password)
}

func verifyParsed(p parsed, password string) bool {
	key, err := pbkdf2.Key(sha256.New, password, p.salt, p.iterations, len(p.key))
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(key, p.key) == 1
}
