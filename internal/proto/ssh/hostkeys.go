package ssh

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"

	xssh "golang.org/x/crypto/ssh"
)

// HostKeyTypes are the host key types pipelette generates. Keys come
// from the standard library's generators and are stored in OpenSSH
// format by x/crypto/ssh; nothing here is home-made cryptography.
var HostKeyTypes = []string{"ed25519", "ecdsa", "rsa"}

var keySetRE = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

// loadHostKeys returns a signer per key type, generating missing keys
// in <state>/ssh/<set>/ssh_host_<type>_key (mode 0600).
func loadHostKeys(stateDir, set string, types []string) ([]xssh.Signer, error) {
	if stateDir == "" {
		return nil, errors.New("no state directory for host keys")
	}
	if !keySetRE.MatchString(set) {
		return nil, fmt.Errorf("invalid key_set %q", set)
	}
	dir := filepath.Join(stateDir, "ssh", set)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	var signers []xssh.Signer
	for _, typ := range types {
		path := filepath.Join(dir, "ssh_host_"+typ+"_key")
		raw, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			raw, err = generate(typ)
			if err == nil {
				err = os.WriteFile(path, raw, 0o600)
			}
		}
		if err != nil {
			return nil, fmt.Errorf("%s host key: %w", typ, err)
		}
		s, err := xssh.ParsePrivateKey(raw)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		signers = append(signers, s)
	}
	return signers, nil
}

func generate(typ string) ([]byte, error) {
	var key crypto.Signer
	var err error
	switch typ {
	case "ed25519":
		_, key, err = ed25519.GenerateKey(rand.Reader)
	case "ecdsa":
		key, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	case "rsa":
		key, err = rsa.GenerateKey(rand.Reader, 3072)
	default:
		return nil, fmt.Errorf("unknown host key type %q", typ)
	}
	if err != nil {
		return nil, err
	}
	block, err := xssh.MarshalPrivateKey(key, "pipelette host key")
	if err != nil {
		return nil, err
	}
	return pem.EncodeToMemory(block), nil
}
