# Conformance: socks

Implements: **RFC 1928** (SOCKS Protocol Version 5), **RFC 1929**
(Username/Password Authentication for SOCKS V5), **SOCKS4** (Ying-Da Lee,
"SOCKS: A protocol for TCP proxy across firewalls"), **SOCKS4A**. As a
proxy to pipelette's own servers only: the port picks the server.

Status legend: **done** (implemented, test named), **refused** (on purpose,
the reason given), **delegated** (handled by another component, named),
**n/a** (does not apply to a server), **todo**.

| Section | Requirement | Status | Test |
|---|---|---|---|
| RFC 1928 3 | method selection; X'FF' when none is acceptable | done | `TestSOCKS5Password` |
| RFC 1928 4 | CONNECT | done, to the pipelette server on DST.PORT | `TestSOCKS5` |
| RFC 1928 4 | BIND, UDP ASSOCIATE | refused: reply X'07' command not supported (nothing is bound on the network) | `TestSOCKS5Bind` |
| RFC 1928 5 | ATYP IPv4, DOMAINNAME, IPv6 | done (logged, the host does not pick the server); others X'08' | `TestSOCKS5` |
| RFC 1928 6 | replies: X'00' succeeded, X'05' refused when no server listens on the port | done; BND.ADDR is 0.0.0.0:0 | `TestSOCKS5` |
| RFC 1929 2 | VER 1, ULEN/UNAME/PLEN/PASSWD; STATUS 0 or failure, then close | done, against the server's accounts; an account without a password takes any PASSWD, empty included | `TestSOCKS5Password`, `TestNoPassword` |
| SOCKS4 | CONNECT, USERID; reply VN 0, CD 90 granted / 91 rejected | done | `TestSOCKS4And4A` |
| SOCKS4 | BIND | refused: CD 91 | |
| SOCKS4 | identd check of USERID (CD 92, 93) | n/a: USERID is logged only | |
| SOCKS4A | DSTIP 0.0.0.x, host name after USERID | done | `TestSOCKS4And4A` |

## Deviations

- The destination host is not resolved or checked: the port picks one of
  pipelette's servers (DECISIONS.md, "Proxies: the port picks the server").
- With `auth: password`, SOCKS4 is rejected (CD 91), as it cannot carry a
  password, unless its USERID names an account without a password: that
  one gets through (`TestNoPassword`).
- A proxy is never its own target.

## Interoperability notes

- TTerm for Linux 2.1.2 offers SOCKS4, SOCKS4A and SOCKS5 for telnet and
  SSH. PuTTY offers SOCKS4 and SOCKS5.
