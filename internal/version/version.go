// Package version holds the build version, set at link time with
// -ldflags "-X github.com/nebuloss/pipelette/internal/version.Version=...".
package version

// Version is "dev" for local builds.
var Version = "dev"
