# Conformance: sftp

Implements: **draft-ietf-secsh-filexfer-02** (SSH File Transfer Protocol,
version 3), and from **OpenSSH `PROTOCOL`, section 4** the extensions
`posix-rename@openssh.com`, `statvfs@openssh.com`,
`fstatvfs@openssh.com`, `fsync@openssh.com` and `limits@openssh.com`.

Status legend: **done** (implemented, test named), **refused** (on purpose,
the reason given), **delegated** (handled by another component, named),
**n/a** (does not apply to a server), **todo**.

| Section | Requirement (MUST / SHOULD / MAY, quoted or summarised) | Status | Test |
|---|---|---|---|
| 2 | runs as the SSH subsystem "sftp" over a channel | delegated: `proto/ssh/conn` calls `Serve` on the channel | |
| 3 | packets are `uint32 length, byte type, data`; length excludes itself | done | `TestInitVersion`, `TestPipelining` |
| 3 | SHOULD support packets of at least 34000 bytes | done (256 KiB, as OpenSSH) | `TestBigFileOffsets`, `TestExtensions` |
| 3 | a length beyond the limit is not allocated; the session ends | done | `TestPacketTooLong`, `TestZeroLengthPacket`, `TestTruncatedPacket`, `FuzzServe` |
| 3 | no limit on outstanding requests; the server reads as it can | done (requests processed in arrival order) | `TestPipelining`, `TestBigFileOffsets` (64 in flight) |
| 3 | new packet types only by version; unknown types answered OP_UNSUPPORTED | done | `TestBadMessages`, `TestSecondInitRefused` |
| 4 | the session starts with INIT; the server answers VERSION with the lowest of both versions | done | `TestInitVersion`, `TestInitLowerVersionAndClientExtensions`, `TestFirstPacketMustBeInit` |
| 4 | extension pairs in VERSION: both strings present | done | `TestInitVersion` |
| 4 | MUST silently ignore unknown extensions | done | `TestInitLowerVersionAndClientExtensions` |
| 5 | ATTRS encoding: flags, then size, uid/gid, permissions, atime/mtime, extended pairs as flagged | done | `TestStat`, `FuzzReader` |
| 5 | the server normally returns all attributes it knows | done (size, uid/gid, permissions with file type, times) | `TestStat` |
| 5 | SHOULD ignore extended attributes not understood | done | `TestBadMessages` |
| 5 | unsupported flag bits are a protocol error | done (BAD_MESSAGE) | `TestBadMessages` |
| 6 | each answer carries its request's id | done | `TestPipelining`, every `client.call` |
| 6 | MUST check the validity of handles (fabricated handles) | done (per-session table, unknown or over 256 bytes = FAILURE) | `TestBogusHandles` |
| 6 | handle strings MUST NOT be longer than 256 bytes | done | `TestHandleLimit` |
| 6.1 | MUST process requests on the same file in order | done (all requests in order) | `TestPipelinedWriteThenRead` |
| 6.2 | names not starting with "/" are relative to the default directory | done ("/") | `TestStat`, `TestRealpath` |
| 6.2 | SHOULD interpret ".." and "."; careful parsing so ".." cannot escape | done (paths cleaned by `vfs.Join`; the tree is the only file system) | `TestRealpath` |
| 6.2 | an empty path is the default directory | done | `TestStat`, `TestRealpath` |
| 6.3 | OPEN with READ, WRITE, APPEND, CREAT, TRUNC, EXCL | done | `TestWriteCreate`, `TestCreateReadOnlyMode` |
| 6.3 | initial attributes for created files (permissions) | done | `TestWriteCreate`, `TestCreateReadOnlyMode` |
| 6.3 | answer HANDLE or STATUS | done | `TestWriteCreate` |
| 6.3 | CLOSE: the handle becomes invalid | done | `TestOpenReadClose` |
| 6.4 | READ returns up to len bytes, STATUS EOF at end of file | done (len capped at 255 KiB, announced by limits@) | `TestOpenReadClose`, `TestReadEmptyFile`, `TestBigFileOffsets` |
| 6.4 | WRITE beyond the end fills the gap with zeros | done (bounded by the quota) | `TestWriteCreate`, `TestQuota` |
| 6.5 | REMOVE; cannot remove directories | done | `TestRemoveMkdirRmdir` |
| 6.5 | RENAME; an error if newpath exists | done | `TestRename` |
| 6.6 | MKDIR with attributes; error if the path exists | done | `TestRemoveMkdirRmdir` |
| 6.6 | RMDIR; error if missing, not empty, or not a directory | done | `TestRemoveMkdirRmdir` |
| 6.7 | OPENDIR errors on non-directories and unreadable directories | done | `TestReaddir`, `TestReaddirUnreadable` |
| 6.7 | READDIR returns one or more names, then EOF | done (100 per answer, "." and ".." first as OpenSSH) | `TestReaddir`, `TestReaddirBatches` |
| 6.7 | READDIR on a file handle is a protocol error | done (FAILURE) | `TestReaddir` |
| 6.8 | STAT, LSTAT, FSTAT answer ATTRS or STATUS | done (LSTAT = STAT: no symbolic links) | `TestStat` |
| 6.9 | SETSTAT, FSETSTAT: size, permissions, times; error if missing or not allowed | done (owner change to another uid refused) | `TestSetstat`, `TestReadOnlyTree`, `TestQuota` |
| 6.10 | READLINK, SYMLINK | refused: the tree has no links; OP_UNSUPPORTED | `TestLinksUnsupported` |
| 6.11 | REALPATH answers one name, absolute and canonical, dummy attributes | done | `TestRealpath` |
| 7 | exactly one answer per request | done | `TestPipelining` |
| 7 | STATUS: code, UTF-8 message, language tag | done ("en") | every `asStatus` |
| 7 | NO_CONNECTION and CONNECTION_LOST MUST NOT be returned by servers | done (never sent) | `TestStatusOf` |
| 7 | HANDLE, DATA, NAME, ATTRS formats | done | `TestReaddir`, `TestBigFileOffsets`, `TestStat` |
| 7 | longname suitable for a listing; recommended `ls -l` layout | done (OpenSSH's `ls_file` layout) | `TestLongname`, `TestReaddir` |
| 8 | EXTENDED: unknown request MUST get OP_UNSUPPORTED | done | `TestExtensions` |
| 8 | EXTENDED_REPLY carries extension data | done | `TestExtensions` |
| 9 | access control by the server; check handle validity | done (vfs permission bits, per-session clone) | `TestReadOnlyTree`, `TestBogusHandles` |
| PROTOCOL 4.3 | posix-rename@openssh.com, version "1": POSIX rename (replaces the target) | done | `TestRename` |
| PROTOCOL 4.4 | statvfs@openssh.com / fstatvfs@openssh.com, version "2": 11 uint64 | done (figures from the quota) | `TestExtensions` |
| PROTOCOL 4.5 | hardlink@openssh.com | refused: no hard links in the tree; OP_UNSUPPORTED, not announced | `TestLinksUnsupported`, `TestInitVersion` |
| PROTOCOL 4.6 | fsync@openssh.com, version "1" | done (memory needs no flush: success after checking the handle) | `TestExtensions` |
| PROTOCOL 4.8 | limits@openssh.com: max packet, read, write, open handles | done (256 KiB, 255 KiB, 255 KiB, 64) | `TestExtensions`, `TestHandleLimit` |

## Deviations

- **Status codes.** Version 3 has no specific codes for "file exists",
  "is a directory", "not a directory", "directory not empty", "quota
  exceeded", "invalid handle": they are FAILURE with that message, as
  OpenSSH does for the same errno values.
- **Handles name paths.** A handle remembers the path it opened, not a
  file object: an open file renamed or removed by another request is
  not followed. Clients rename after CLOSE, so none is known to notice.
- **Created read-only files.** A file created by OPEN with a mode
  lacking write (or read) permission is created usable for that handle
  and given its mode at CLOSE (or at an explicit FSETSTAT), as POSIX
  `open(O_CREAT)` lets the creator use its descriptor.
- **File size ceiling.** A WRITE or SETSTAT size beyond the quota fails
  with "quota exceeded" even when few bytes are written: the in-memory
  file would hold the gap. Without a quota the ceiling is 1 GiB ("file
  too large").
- **Ownership.** All files belong to uid/gid 1000, user "pipelette";
  SETSTAT to another owner is PERMISSION_DENIED.
- **Version below 3.** A client asking for 1 or 2 gets that number back
  and the version 3 behaviour.
- **INIT ordering.** A packet before INIT, or a malformed INIT, ends the
  session (OpenSSH does the same); a second INIT is answered
  OP_UNSUPPORTED.

## Interoperability notes

- OpenSSH's `sftp` calls `limits@openssh.com` and sizes its requests on
  the answer; older clients use 32 KiB reads, well inside the limits.
- REALPATH does not require the path to exist, as OpenSSH (clients
  canonicalise upload targets before creating them).
- READDIR lists "." and ".." as `readdir(3)` gives them to OpenSSH;
  clients filter them.
