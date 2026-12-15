# Conformance: kermit

Implements: **the Kermit Protocol Manual, 6th edition** (Frank da Cruz,
1987), the remote side of a transfer as C-Kermit's `kermit -s` and
`kermit -r` are, with the **long packet** and **attribute packet**
extensions as C-Kermit implements them. The shell's `kermit` command
(`internal/backend/shell/kermit.go`) runs it on the session in raw mode.

Status legend: **done** (implemented, test named), **refused** (on purpose,
the reason given), **delegated** (handled by another component, named),
**n/a** (does not apply to a server), **todo**.

| Section | Requirement | Status | Test |
|---|---|---|---|
| 2.1.2 | `tochar`, `unchar`, `ctl` | done | `TestEncodeExamples`, `TestPacketRoundTrip` |
| 4 | packet: MARK (SOH) LEN SEQ TYPE DATA CHECK, then the other side's EOL; LEN counts SEQ to CHECK; SEQ mod 64 | done | `TestPacketRoundTrip`, `TestRealSendInit` |
| 4 | the other side's NPAD padding characters PADC before each packet | done | (`link.send`) |
| 4 | a MARK inside a packet starts a new packet | done | `FuzzRead` |
| 4 | characters between packets are ignored | done | `TestBareControlsInPacket`, `TestKermitSend` |
| 5, 6.2 | stop-and-wait: each packet acknowledged (Y) before the next; NAK (N) or timeout: the same packet again | done | `TestTransferNoisyLine`, `TestTimeout` |
| 6.2 | a NAK for packet n+1 is an ACK for packet n | done (not for the S packet, whose ACK carries parameters) | `TestTransferNoisyLine` |
| 6.2 | receiver: a damaged packet or a timeout gets a NAK for the packet expected | done | `TestTransferNoisyLine`, `TestTimeout` |
| 6.2 | receiver: the previous packet again (ACK lost) gets the same ACK again | done | `TestTransferNoisyLine` (duplicated packets) |
| 6.2 | a retry limit ends the transfer, with an E packet | done (10 retries) | `TestTimeout`, `TestKermitTimeout` |
| 6.3 | block check 1: `tochar((s + ((s & 192)/64)) & 63)` | done | `TestCheck1` |
| 6.3 | block check 2: 12-bit sum in two characters | done | `TestCheck2`, `TestTransferBothConfigs` |
| 6.3 | block check 3: CRC-CCITT, the manual's algorithm | done | `TestCRC16` (catalogue check value 0x2189) |
| 6.3 | the S packet and its ACK always use block check 1 | done | `TestRealSendInit` |
| 6.4 | control prefixing: QCTL then `ctl(c)`; QCTL itself (and active QBIN, REPT) quoted | done (everything prefixed when sending: the safest reading) | `TestEncodeExamples`, `TestEncodeAllBytes` |
| 6.5 | 8th-bit prefixing when one side asks with a character and the other agrees (`Y` or the same character) | done | `TestInitDefaultsAndBlanks`, `TestTransferSevenBit` |
| 6.6 | repeat counts: REPT `tochar(n)` then the (prefixed) character, n up to 94 | done (both sides must name the same character) | `TestEncodeExamples`, `TestEncodeAllBytes` |
| 6.7 | Send-Init fields MAXL TIME NPAD PADC EOL QCTL QBIN CHKT REPT CAPAS; missing or blank fields take their defaults | done | `TestRealSendInit`, `TestInitDefaultsAndBlanks` |
| 6.7 | the receiver's ACK to S carries its own parameters; both use the result | done | `TestRealSendInit` |
| 6.7 | different CHKT: type 1 | done | `TestInitDefaultsAndBlanks` |
| 5.1 | sender: S, then for each file F, (A), D..., Z; then B | done | `TestTransferBothConfigs` |
| 5.2 | receiver: S, F, (A), D..., Z (`D` in Z: discard), B | done | `TestTransferBothConfigs`, `TestReceiveRefusals` |
| 5 | E packet from the other side ends the transfer, its message shown | done | `TestReceiveCancelled`, `TestReceiveRefusals` |
| 5 | ACK to D with `X` (stop this file) or `Z` (stop the batch): Z with `D`, then the next file or B | done | `TestReceiveStopsFileOverQuota` |
| — | Ctrl-C Ctrl-C from the user ends the transfer at once | done (between packets) | `TestReceiveCancelled`, `TestSendCancelledMidFile`, `TestKermitCancel` |
| ext | long packets: CAPAS bit 2 both ways; LEN 0, LENX1 LENX2, HCHECK; MAXLX1/MAXLX2 (default 500) | done (received up to 9024) | `TestPacketRoundTrip`, `TestLongHeaderCheck`, `TestKermitSend` |
| ext | extra-long packets (LEN 1, 2) | refused: C-Kermit does not send them unless asked; 9024 is its own limit too | |
| ext | attribute packet A, CAPAS bit 8 both ways: sent `"` (type `B8`), `1` (length), `!` (K), `#` (date); received `1`, `!` (refused by length: ACK `N1`), `#` | done | `TestAttributes`, `TestReceiveRefusals`, `TestKermitReceiveQuota` |
| ext | sliding windows (CAPAS bit 4, WINDO) | refused: window 1 offered; stop-and-wait over a reliable TCP stream loses little, and a window needs selective retransmission and a table of packets in flight | `TestRealSendInit` |
| ext | RESEND, locking shifts, checkpointing (CAPAS bits 16, 32; further fields) | refused: not needed for whole binary files; the bits are not offered | |
| 7 | text mode (record format conversion, character sets) | refused: binary only (`-i` accepted); the content is a test file system's | |
| 9 | server mode (I, R, G, C packets), X (text to the screen) | refused: `kermit -s` and `-r` only; such a packet gets an E | |
| — | parity | refused: TCP is 8 bits; with `set parity space` C-Kermit asks for 8th-bit prefixing, which works | interop `raw7` |

## Deviations

- MAXL and MAXLX are read as counting the whole packet: data fields are
  one or two characters shorter than the largest the other side would
  take, so every reading of the fields fits.
- Ctrl-C Ctrl-C cancels only between packets: C-Kermit's default
  `prefixing cautious` sends most control characters bare, Ctrl-C
  included, inside packets.
- Sending waits one second before the first S packet (C-Kermit's
  `SET DELAY`), so that a client reading "KERMIT READY TO SEND" before
  its `receive` does not swallow it.

## Interoperability notes

- C-Kermit 10.0 (Debian `ckermit` 416~beta12), `scripts/interop-kermit.sh`:
  raw TCP, telnet and SSH (pty), both directions, every byte value and
  300 KB of random data, compared byte for byte; also with
  `set parity space` + `set prefixing all` + block check 1 + no repeat
  counts + 90-character packets + no attributes (8th-bit prefixing, short
  packets), and with block check 2.
- C-Kermit leaves control characters unprefixed by default ("cautious"):
  the packet reader takes every byte but MARK as packet content.
- Its Send-Init: `~/ @-#Y3~^>J)0___^"U1@` (MAXL 94, TIME 15, QBIN `Y`,
  CHKT 3, REPT `~`, CAPAS long packets, windows, attributes, RESEND,
  locking shifts, window 30, MAXLX 3999, then checkpointing and
  WHATAMI fields, ignored).
- Over a raw socket, C-Kermit's SEND first types `kermit -ir` and a CR,
  then sends S at once: the shell keeps what came after the command
  line (typed ahead) for the command, so the S is not lost.
