package ssh

import (
	"fmt"
	"slices"

	xssh "golang.org/x/crypto/ssh"
)

// Algorithm profiles are built only from the names x/crypto/ssh exports.
const (
	ProfileModern = "modern"
	ProfileLegacy = "legacy"
	ProfileCustom = "custom"
)

// CustomAlgorithms lists algorithms explicitly ("algorithms": "custom").
type CustomAlgorithms struct {
	Kex      []string `json:"kex,omitempty"`
	Ciphers  []string `json:"ciphers,omitempty"`
	MACs     []string `json:"macs,omitempty"`
	HostKeys []string `json:"host_keys,omitempty"`
}

// algorithms returns the set a listener offers.
//
//   - modern: what x/crypto/ssh considers secure, without SHA-1 key
//     exchange (RFC 9142 says SHOULD NOT) and without ssh-rsa signatures;
//   - legacy: everything x/crypto/ssh implements, insecure included, to
//     test old clients;
//   - custom: the lists given, each checked against what x/crypto/ssh
//     implements.
func algorithms(profile string, custom *CustomAlgorithms) (xssh.Algorithms, error) {
	sup, ins := xssh.SupportedAlgorithms(), xssh.InsecureAlgorithms()
	switch profile {
	case "", ProfileModern:
		return xssh.Algorithms{
			KeyExchanges: sup.KeyExchanges,
			Ciphers:      sup.Ciphers,
			MACs:         sup.MACs,
			HostKeys:     sup.HostKeys,
		}, nil
	case ProfileLegacy:
		return xssh.Algorithms{
			KeyExchanges: slices.Concat(sup.KeyExchanges, ins.KeyExchanges),
			Ciphers:      slices.Concat(sup.Ciphers, ins.Ciphers),
			MACs:         slices.Concat(sup.MACs, ins.MACs),
			HostKeys:     slices.Concat(sup.HostKeys, ins.HostKeys),
		}, nil
	case ProfileCustom:
		if custom == nil {
			return xssh.Algorithms{}, fmt.Errorf(`"algorithms": "custom" needs "custom"`)
		}
		all := func(get func(xssh.Algorithms) []string) []string {
			return slices.Concat(get(sup), get(ins))
		}
		check := func(kind string, want []string, known []string) error {
			for _, w := range want {
				if !slices.Contains(known, w) {
					return fmt.Errorf("%s %q is not implemented by x/crypto/ssh", kind, w)
				}
			}
			return nil
		}
		a := xssh.Algorithms{KeyExchanges: custom.Kex, Ciphers: custom.Ciphers, MACs: custom.MACs, HostKeys: custom.HostKeys}
		for _, c := range []struct {
			kind  string
			want  []string
			known []string
		}{
			{"key exchange", a.KeyExchanges, all(func(x xssh.Algorithms) []string { return x.KeyExchanges })},
			{"cipher", a.Ciphers, all(func(x xssh.Algorithms) []string { return x.Ciphers })},
			{"MAC", a.MACs, all(func(x xssh.Algorithms) []string { return x.MACs })},
			{"host key algorithm", a.HostKeys, all(func(x xssh.Algorithms) []string { return x.HostKeys })},
		} {
			if err := check(c.kind, c.want, c.known); err != nil {
				return xssh.Algorithms{}, err
			}
		}
		if len(a.KeyExchanges) == 0 {
			a.KeyExchanges = sup.KeyExchanges
		}
		if len(a.Ciphers) == 0 {
			a.Ciphers = sup.Ciphers
		}
		if len(a.MACs) == 0 {
			a.MACs = sup.MACs
		}
		if len(a.HostKeys) == 0 {
			a.HostKeys = sup.HostKeys
		}
		return a, nil
	}
	return xssh.Algorithms{}, fmt.Errorf("unknown algorithms profile %q (modern, legacy or custom)", profile)
}

// restrictSigners limits each host key to the signature algorithms of
// the profile (an RSA key would otherwise also sign with ssh-rsa).
func restrictSigners(signers []xssh.Signer, hostKeyAlgos []string) ([]xssh.Signer, error) {
	var out []xssh.Signer
	for _, s := range signers {
		as, ok := s.(xssh.AlgorithmSigner)
		if !ok {
			out = append(out, s)
			continue
		}
		var algos []string
		for _, a := range hostKeyAlgos {
			if keyFormatOf(a) == s.PublicKey().Type() {
				algos = append(algos, a)
			}
		}
		if len(algos) == 0 {
			continue
		}
		ms, err := xssh.NewSignerWithAlgorithms(as, algos)
		if err != nil {
			return nil, err
		}
		out = append(out, ms)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no host key matches the host key algorithms %v", hostKeyAlgos)
	}
	return out, nil
}

// keyFormatOf maps a signature algorithm to its key format (RFC 8332:
// rsa-sha2-* sign with "ssh-rsa" keys).
func keyFormatOf(algo string) string {
	switch algo {
	case xssh.KeyAlgoRSASHA256, xssh.KeyAlgoRSASHA512:
		return xssh.KeyAlgoRSA
	}
	return algo
}
