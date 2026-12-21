# Conformance: ibm5250 (the 5250 display, a form terminal)

Implements: **IBM SA21-9247** (5250 Functions Reference) for the data
stream a test application needs, in the records of **RFC 1205** section
3 (the GDS header), in the host's EBCDIC code page. The wire (TN5250,
automatic sign-on, printers) is `internal/proto/telnet/tn5250`. Tests
named `TestDevice*`, `TestPanelsRender`, `TestCodePage` (this package's)
run on a scripted record channel; the others are tn5250's, a scripted
terminal against a real server.

Status legend: **done** (implemented, test named), **refused** (on purpose,
the reason given), **delegated** (handled by another component, named),
**n/a** (does not apply to a server), **todo**.

| Section | Requirement | Status | Test |
|---|---|---|---|
| RFC 1205 3 | GDS header: length, type 12A0, variable header (flags, opcode) | done | `TestRecord` |
| RFC 1205 3 | opcodes Put/Get (sent), No-op with ATN or SRQ flags (received) | done | `TestWide` |
| SA21-9247 | Clear Unit, Clear Unit Alternate (27x132) | done | `TestWide`, `TestNarrow` |
| SA21-9247 | Write To Display, SOH, SBA, SF (FFW, attribute, length), IC, RA | done | `TestPanelsRender` |
| SA21-9247 | display attributes 20 to 3F (colour, reverse, underline, blink, non-display) | done | `TestPanelsRender` |
| SA21-9247 | Read MDT Fields; inbound cursor, AID, SBA + data | done | `TestWide` |
| SA21-9247 | Write Structured Field 5250 Query; the reply's device type and model | done | `TestWide` |
| Device | the screen from the terminal type's entry (`term.Profiles`: 24x80 or 27x132); AIDs as form keys, F1 to F24, Help, Roll Up and Down, Print, Record Backspace; the RFC 2877/4777 environment on the Terminal panel | done | `TestDeviceOpen`, `TestDeviceRead`, `TestIBMEnv` |

## Deviations

- This package is the forms application's form terminal
  (`form.Terminal`: panels rendered as Write To Display, AIDs and the
  Attention and System Request flags read back as keys and named
  fields). It knows nothing of telnet: it reads and writes the session's
  record channel (`termio.Channel`). The GDS header is the device's: its
  opcode is what the host asks of the display, its flags carry two keys
  (Attention, System Request), and nothing in it is negotiated.

## Interoperability notes

See `internal/proto/telnet/tn5250/CONFORMANCE.md`.
