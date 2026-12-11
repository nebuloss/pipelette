# Conformance: small services

Implements: **RFC 862** (Echo), **RFC 863** (Discard), **RFC 864**
(Character Generator), **RFC 867** (Daytime), **RFC 868** (Time), TCP
variants only.

| RFC / section | Requirement | Status | Test |
|---|---|---|---|
| 862, TCP | send back any data received, until the calling user terminates | done | `TestEcho` |
| 862, UDP | echo datagrams | todo (needs a UDP transport) | |
| 863, TCP | throw away any data received | done | `TestDiscard` |
| 864, TCP | send data until the caller closes; ignore data received | done | `TestChargen` |
| 864, data syntax | 72-character lines of the 95 printable characters, each starting one character later | done | `pattern.TestChargenRFC864` (the RFC's example lines) |
| 867, TCP | send the current date and time as an ASCII string, then close | done | `TestDaytime` |
| 867, syntax | "no specific syntax"; the suggested "Weekday, Month Day, Year Time-Zone" is used | done | `TestDaytime` |
| 868, TCP | send the time as a 32-bit binary number of seconds since 1900-01-01 00:00 GMT, then close | done | `TestTime`, `TestTimeValueRFC868` (the RFC's four examples) |
| 862-868, UDP | | todo (needs a UDP transport) | |

## Deviations

None.

## Interoperability notes

RFC 868's 32-bit field wraps on 2036-02-07; pipelette sends the wrapped
value, as the RFC's arithmetic implies.
