# Conformance: httpconnect

Implements: **RFC 9110** 9.3.6 (CONNECT) and 11.7 (Proxy-Authenticate,
Proxy-Authorization), **RFC 9112** (HTTP/1.1 message syntax, through
`net/http.ReadRequest`), **RFC 7617** (Basic). A tunnelling proxy to
pipelette's own servers only: the port picks the server.

Status legend: **done** (implemented, test named), **refused** (on purpose,
the reason given), **delegated** (handled by another component, named),
**n/a** (does not apply to a server), **todo**.

| Section | Requirement | Status | Test |
|---|---|---|---|
| RFC 9110 9.3.6 | CONNECT authority-form host:port; 2xx, then the tunnel | done, to the pipelette server on the port | `TestConnect` |
| RFC 9110 9.3.6 | data sent by the client right after the request | done: forwarded once the tunnel opens | `TestConnect` |
| RFC 9110 9.3.6 | target unreachable | done: 502 | `TestRefusals` |
| RFC 9110 15.5.6 | other methods (a forward proxy's GET) | refused: 405 with `Allow: CONNECT`, nothing is fetched | `TestRefusals` |
| RFC 9110 15.5.1 | CONNECT without a port | done: 400 | `TestRefusals` |
| RFC 9110 11.7.1 | 407 with Proxy-Authenticate | done, Basic realm "pipelette"; the connection stays open for the retry | `TestProxyAuth` |
| RFC 7617 | Basic credentials | done, against the server's accounts; an account without a password takes any password, empty (`user:`) included | `TestProxyAuth`, `TestNoPassword` |
| RFC 9112 | request syntax | delegated: `net/http.ReadRequest` | |
| RFC 6585 5 | request line and header too large | done: 431 past 64 KiB, then the connection closes | `TestHeaderBounded` |

## Deviations

- The host is not resolved or checked (DECISIONS.md, "Proxies: the port
  picks the server").

## Interoperability notes

- TTerm for Linux 2.1.2 "HTTP tunnel" and PuTTY's "HTTP" proxy send
  CONNECT, retrying with Proxy-Authorization after a 407.
