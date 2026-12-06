// Package version holds the build version, set with -ldflags.
package version

// Version is set at build time: -X .../internal/version.Version=v0.1.0
var Version = "dev"
