pipelette test file system
==========================

Everything here lives in memory. Your changes are private to this session
and vanish when it ends. Nothing on the server's disk can be reached.

/empty                  a 0-byte file
/one-byte               a 1-byte file ("x")
/lines.txt              1000 numbered lines
/crlf.txt               lines ending with CR LF
/no-final-newline.txt   last line without a newline
/big/                   large generated files (read-only)
/unicode/               non-ASCII file names and contents
/names/                 awkward file names (spaces, quotes, very long)
/deep/                  a 16-level deep directory
/readonly/              a directory you cannot write into
/upload/                a writable directory for your uploads
