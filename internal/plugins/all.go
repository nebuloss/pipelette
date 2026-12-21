// Package plugins links every built-in extension into the binary. Adding
// an extension is one blank import here; nothing else in the core changes.
package plugins

import (
	// Transports.
	_ "github.com/nebuloss/pipelette/internal/transport/tcp"
	_ "github.com/nebuloss/pipelette/internal/transport/tls"

	// Protocols.
	_ "github.com/nebuloss/pipelette/internal/proto/ftp"
	_ "github.com/nebuloss/pipelette/internal/proto/hpvt"
	_ "github.com/nebuloss/pipelette/internal/proto/httpconnect"
	_ "github.com/nebuloss/pipelette/internal/proto/raw"
	_ "github.com/nebuloss/pipelette/internal/proto/smallsvc"
	_ "github.com/nebuloss/pipelette/internal/proto/socks"
	_ "github.com/nebuloss/pipelette/internal/proto/ssh"
	_ "github.com/nebuloss/pipelette/internal/proto/telnet"
	_ "github.com/nebuloss/pipelette/internal/proto/telnet/opts"
	_ "github.com/nebuloss/pipelette/internal/proto/telnet/tn3270"
	_ "github.com/nebuloss/pipelette/internal/proto/telnet/tn5250"

	// Form terminal devices (form.Open binds them).
	_ "github.com/nebuloss/pipelette/internal/form/charmode"
	_ "github.com/nebuloss/pipelette/internal/form/hpblock"
	_ "github.com/nebuloss/pipelette/internal/form/ibm3270"
	_ "github.com/nebuloss/pipelette/internal/form/ibm5250"

	// Backends.
	_ "github.com/nebuloss/pipelette/internal/backend/echo"
	_ "github.com/nebuloss/pipelette/internal/backend/forms"
	_ "github.com/nebuloss/pipelette/internal/backend/menu"
	_ "github.com/nebuloss/pipelette/internal/backend/mpe"
	_ "github.com/nebuloss/pipelette/internal/backend/progress"
	_ "github.com/nebuloss/pipelette/internal/backend/shell"

	// Terminal profiles and test screens (data, embedded).
	_ "github.com/nebuloss/pipelette/internal/screens"
	_ "github.com/nebuloss/pipelette/internal/term"
)
