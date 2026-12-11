# Conformance: scp

Implements: **the rcp/scp protocol as OpenSSH's `scp.c` speaks it**
(remote side: `sink` for `scp -t`, `source`/`rsource` for `scp -f`,
`response`, `run_err`). There is no specification; section names below
are the `scp.c` functions.

Status legend: **done** (implemented, test named), **refused** (on purpose,
the reason given), **delegated** (handled by another component, named),
**n/a** (does not apply to a server), **todo**.

| Section | Behaviour of scp.c | Status | Test |
|---|---|---|---|
| main | remote options `-t`, `-f`, `-r`, `-p`, `-d`, `-v`, clustered, `--` ends options | done (`-q` also accepted) | `TestUploadTreePreserve`, `TestUsage` |
| main | `-f` is tested before `-t` | done | `TestSourceWinsAndTrailingSlash` |
| main | the exec request runs scp | delegated: `proto/ssh/conn` splits the command and calls `Run` | |
| verifydir | `-d`: the target must be a directory, else error and exit 1 | done | `TestUploadErrors/target_must_be_a_directory` |
| sink | more than one target: "ambiguous target", exit 1 | done | `TestAmbiguousTarget` |
| sink | sends a 0 byte when ready, at start and for each entered directory | done | `TestUploadFile`, `TestUploadTreePreserve` |
| sink | end of input between records ends the transfer | done | `TestUploadFile` |
| sink | a record starting with a newline: "unexpected <newline>" | done | `TestUploadFatalRecords` |
| sink | 0x01 record from the peer: counted, continue; 0x02: exit 1 | done | `TestUploadErrors/peer_error_then_fatal` |
| sink | `E`: ack, leave the directory | done | `TestUploadTreePreserve` |
| sink | `T<mtime> <usec> <atime> <usec>`: checked field by field, usec in 0..999999, ack, applies to the next C or D; seconds overflowing are ignored | done | `TestParseRecord`, `TestUploadTreePreserve` |
| sink | a first line that is no record is the peer's message: shown, exit 1 | done | `TestUploadFatalRecords` |
| sink | later non-records: "protocol error: expected control record" | done | `TestUploadFatalRecords` |
| sink | `C`/`D` mode: four octal digits then a space ("bad mode", "mode not delimited") | done | `TestParseRecord`, `TestUploadFatalRecords` |
| sink | size: digits ("size not present"), a space ("size not delimited"), within off_t ("size out of range") | done | `TestParseRecord`, `TestUploadFatalRecords` |
| sink | name empty, with "/", "." or "..": "error: unexpected filename", exit 1 (CVE-2018-20685, CVE-2019-6111 class) | done | `TestUploadFatalRecords`, `FuzzSink` |
| sink | without `-p` the mode is masked by the umask | done (umask 022) | `TestUploadUmaskAndExisting` |
| sink | target directory: name appended; otherwise the target is the file name | done | `TestUploadFile`, `TestUploadRelativeAndRenaming` |
| sink | `D` without `-r`: protocol error | done | `TestUploadFatalRecords` |
| sink | `D` onto a non-directory: "Not a directory" warning, continue | done | `TestUploadErrors/directory_in_the_way` |
| sink | new directory created with u+rwx, given its mode after its content; times after content | done | `TestUploadTreePreserve` |
| sink | existing directory: mode changed only with `-p` | done | `TestUploadExistingDirMode` |
| sink | `C`: open fails: warning (strerror), no ack, the sender skips the data | done | `TestUploadErrors/read-only_directory`, `TestUploadErrors/directory_in_the_way` |
| sink | `C`: ack, read exactly size bytes, read the sender's status byte, then ack or warning | done | `TestUploadFile` |
| sink | existing file keeps its mode without `-p`; `-p` sets the sent mode | done | `TestUploadUmaskAndExisting`, `TestUploadTreePreserve` |
| sink | `-p`: utimes after the data; a failure is a warning instead of the ack | done (vfs Chtimes) | `TestUploadTreePreserve` |
| sink | lost connection inside data: exit 1 | done | `TestUploadErrors/lost_connection_in_data` |
| sink | control line buffer 2048 bytes | done (longer lines: protocol error) | `TestUploadFatalRecords` |
| source | waits for the sink's first status byte | done | `TestDownloadWire` |
| source | trailing slashes removed from operands | done | `TestSourceWinsAndTrailingSlash` |
| source | missing / unreadable operand: "name: strerror" warning, next operand | done | `TestDownloadErrors` |
| source | name with a newline: "skipping, filename contains a newline" | done | `TestDownloadErrors` |
| source | directory without `-r`: "not a regular file" | done | `TestDownloadErrors` |
| source | `-p`: `T<mtime> 0 <atime> 0` before C/D, response checked | done | `TestDownloadWire`, `TestDownloadRecursivePreserve` |
| source | `C%04o <size> <last component>`, response; a refusal skips the file | done | `TestDownloadWire`, `TestDownloadPeerRefuses` |
| source | data in blocks, then a 0 byte; on read error zeros and a warning instead | done | `TestDownloadBig`, `TestDownloadWire` |
| rsource | unreadable directory: warning; `D%04o 0 <name>`, entries except "." "..", `E` | done | `TestDownloadRecursivePreserve`, `TestDownloadErrors` |
| response | 0 ok; 1 warning (counted, item skipped); 2 or other: read the message, exit 1 | done | `TestDownloadPeerRefuses` |
| run_err | `0x01 "scp: " message "\n"`, error counted, exit status 1 at the end | done | `TestUploadErrors` |
| remote shell | wildcards in `-f` operands expanded as the remote shell would | done (`*`, `?`, `[...]`, no leading-dot match, unmatched kept as written) | `TestDownloadGlob` |
| (none) | no write outside the target: names checked, paths cleaned by `vfs.Join` in the session's tree only | done | `FuzzSink` |

## Deviations

- **0x02 is never sent.** scp.c's `run_err` always sends 0x01, even
  before a fatal exit (`SCREWUP`); the same is done here. 0x02 from the
  peer is understood.
- **Quota.** An upload whose announced size exceeds the remaining quota
  is refused at its `C` record ("Disk quota exceeded"), before the data,
  so the client skips it. Without a quota the ceiling is 1 GiB.
- **Uploads are written whole.** A file's data is gathered and written
  once, after the transfer (the vfs copies a file on every write).
- **Nesting.** More than 256 nested `D` records is a protocol error:
  each level is a recursive call chosen by the sender.
- **Long control lines** (over 2048 bytes) are a protocol error, where
  scp.c would split them and then fail on the remainder.
- **Newlines in messages** are replaced by spaces, so a message is one
  record.
- **The umask** is a fixed 022 (no account to take it from).

## Interoperability notes

- OpenSSH's client sends `scp [-v] [-r] [-p] [-d] -t [--] target` and
  `scp ... -f [--] source`; `--` appears when the path starts with "-".
- Since OpenSSH 9.0 the `scp` client uses SFTP by default; `scp -O`
  forces this protocol. PuTTY's `pscp` uses it with `-scp`, or when SFTP
  is missing.
