// Package matrix holds the generated test matrix (matrix_test.go): every
// protocol that runs terminal sessions, against one terminal type of each
// device class and block family, against every application, all read
// from the registries (plugin.Protocols, term.Profiles, plugin.Backends),
// so a new extension is tested against the others without a line here.
// It has no code of its own: it sits above every extension and the web
// terminal's client (admin/termclient), which drives the sessions.
package matrix
