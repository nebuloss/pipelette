// Package scp is the server side of the scp/rcp protocol, the program
// OpenSSH's scp client starts on the remote host ("scp -t" to receive
// files, "scp -f" to send them), here running against the session's
// in-memory file system (internal/vfs) instead of the host's disk.
//
// The protocol has no specification. The reference followed is the
// behaviour of OpenSSH's scp.c (functions sink, source, rsource,
// response, run_err), which inherits it from BSD rcp(1):
//
//	https://github.com/openssh/openssh-portable/blob/master/scp.c
//
// PuTTY's pscp falls back to it when the server has no SFTP.
// CONFORMANCE.md lists every behaviour reproduced, with its test.
package scp
