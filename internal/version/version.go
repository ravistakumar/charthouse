// Package version reports the version of the running binary.
package version

import "runtime/debug"

// Version is set at build time with
// -ldflags "-X github.com/ravistakumar/charthouse/internal/version.Version=v0.1.0".
// Left empty, Get falls back to the module version Go records in the binary.
var Version = ""

// Get returns the version this binary was built as: the -ldflags value if
// set; else the main module's version, which `go install …@v0.1.0` records
// as "v0.1.0" (and a build in a git checkout as a pseudo-version); else
// "dev".
func Get() string {
	info, ok := debug.ReadBuildInfo()
	return resolve(Version, info, ok)
}

func resolve(ldflags string, info *debug.BuildInfo, ok bool) string {
	if ldflags != "" {
		return ldflags
	}
	if ok && info != nil {
		if v := info.Main.Version; v != "" && v != "(devel)" {
			return v
		}
	}
	return "dev"
}
