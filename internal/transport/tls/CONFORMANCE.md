# Conformance: tls (transport)

Implements: **RFC 8446** (TLS 1.3), **RFC 5246** (TLS 1.2), **RFC 4346**
(TLS 1.1), **RFC 2246** (TLS 1.0), all through Go's `crypto/tls`; the
certificate per **RFC 5280** through `crypto/x509`. Nothing cryptographic
is written here: the package chooses versions, suites and a certificate,
and logs the outcome.

Status legend: **done** (implemented, test named), **refused** (on purpose,
the reason given), **delegated** (handled by another component, named),
**n/a** (does not apply to a server), **todo**.

| Section | Requirement | Status | Test |
|---|---|---|---|
| RFC 8446 4.1 | version and suite negotiation | delegated: `crypto/tls`, bounded by `min_version`/`max_version` | `TestVersionsAndSuites` |
| RFC 2246 | TLS 1.0, as TTerm offers by default | done (`min_version` 1.0 by default) | `TestVersionsAndSuites` |
| RFC 5246 7.4.3 | RSA key exchange | done with `ciphers: legacy` (the default), RSA certificate | `TestVersionsAndSuites` |
| RFC 6101 | SSL 3.0 | refused: Go no longer implements it; the handshake fails and is logged | |
| RFC 8446 4.4.2 | server certificate | done: self-signed RSA 2048, per `cert_set`, kept | `TestCertificateKept` |
| RFC 8446 4.3.2 | client certificates | n/a: not asked for (TTerm can send one; not checked) | |
| RFC 6066 3 | SNI | done: logged (`server_name`), one certificate whatever the name | |

## Deviations

- Insecure suites (CBC, 3DES, RSA key exchange) are offered by default: a
  test server serves old clients; `ciphers: modern` turns them off.

## Interoperability notes

- TTerm for Linux 2.1.2 "SSL" security: TLS from the first byte (no
  STARTTLS), SSL 3.0 and TLS 1.0 ticked by default, 1.1 and 1.2 not.
