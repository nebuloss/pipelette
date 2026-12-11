// Package sftp is the server side of the SSH File Transfer Protocol,
// version 3, serving the session's in-memory file system (internal/vfs).
// It runs inside the SSH "sftp" subsystem channel and contains no
// cryptography: the channel is already encrypted by x/crypto/ssh.
//
// SFTP has no RFC. The documents implemented are:
//
//	draft-ietf-secsh-filexfer-02  SSH File Transfer Protocol (version 3)
//	OpenSSH PROTOCOL, section 4   SFTP extensions: posix-rename@openssh.com,
//	                              statvfs@openssh.com, fstatvfs@openssh.com,
//	                              fsync@openssh.com, limits@openssh.com
//
// Version 3 is what OpenSSH, PuTTY's psftp, WinSCP and FileZilla speak.
// CONFORMANCE.md lists every requirement with its status and test.
package sftp
