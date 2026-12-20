package cli

import "runtime/debug"

// releaseVersion is set by scripts/release.sh.
var releaseVersion string

// version is the release number, or the commit for a copy built with go install.
func version() string {
	if releaseVersion != "" {
		return releaseVersion
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}
	return "unknown"
}
