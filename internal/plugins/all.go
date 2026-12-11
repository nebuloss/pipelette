// Package plugins links every built-in extension into the binary. Adding
// an extension is one blank import here; nothing else in the core changes.
package plugins

import (
	// Transports.
	_ "github.com/nebuloss/pipelette/internal/transport/tcp"

	// Protocols.
	_ "github.com/nebuloss/pipelette/internal/proto/raw"
	_ "github.com/nebuloss/pipelette/internal/proto/smallsvc"

	// Backends.
	_ "github.com/nebuloss/pipelette/internal/backend/echo"
	_ "github.com/nebuloss/pipelette/internal/backend/shell"
)
