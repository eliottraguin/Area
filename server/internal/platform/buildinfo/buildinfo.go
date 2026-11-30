// Package buildinfo exposes the version and commit embedded in the binary.
//
// Release builds set both values with:
//
//	-ldflags "-X github.com/eliottraguin/area/server/internal/platform/buildinfo.version=v1.2.3
//	          -X github.com/eliottraguin/area/server/internal/platform/buildinfo.commit=<sha>"
//
// Local builds fall back to the VCS information recorded by the Go toolchain.
package buildinfo

import "runtime/debug"

// Set at link time; see the package documentation.
var (
	version = ""
	commit  = ""
)

// Info identifies the running binary.
type Info struct {
	Version string
	Commit  string
}

// Get returns the build information, falling back to "dev" and the VCS
// revision when the linker flags were not set.
func Get() Info {
	info := Info{Version: version, Commit: commit}
	if info.Version == "" {
		info.Version = "dev"
	}
	if info.Commit == "" {
		info.Commit = vcsRevision()
	}
	return info
}

func vcsRevision() string {
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	for _, s := range bi.Settings {
		if s.Key == "vcs.revision" {
			return s.Value
		}
	}
	return "unknown"
}
