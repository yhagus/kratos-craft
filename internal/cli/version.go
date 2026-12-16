package cli

import (
	"runtime/debug"
	"strings"

	"golang.org/x/mod/module"
	"golang.org/x/mod/semver"
)

// devVersion is the version of builds that are neither release builds nor
// installed from a tagged module version.
const devVersion = "0.1.0-dev"

// Version is the semantic version of the CLI and its embedded templates,
// without a leading v. Release builds set it with
// -ldflags "-X github.com/yhagus/kratos-craft/internal/cli.Version=1.2.3".
var Version = devVersion

// installedVersion reports the version of the running binary: Version when
// a release build stamped it, the module version when it was installed with
// `go install github.com/yhagus/kratos-craft/cmd/kratos-craft@vX.Y.Z`, and
// devVersion otherwise. Untagged builds record a pseudo-version or a
// +dirty build suffix, which name a commit rather than a release.
func installedVersion() string {
	if Version != devVersion {
		return Version
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return Version
	}
	v := info.Main.Version
	if !semver.IsValid(v) || semver.Build(v) != "" || module.IsPseudoVersion(v) {
		return Version
	}
	return strings.TrimPrefix(v, "v")
}
