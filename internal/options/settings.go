package options

import (
	"fmt"
	"slices"
	"strings"
)

type Settings struct {
	Transport, DB, ORM, Pattern, Layout, DevEnv, CI string
	NoEmailVerification, NoCSRF, NoInstall, NoGit   bool
}

func Defaults() Settings {
	return Settings{Transport: "both", DB: "postgres", ORM: "gorm", Pattern: "standard", Layout: "layer", DevEnv: "local", CI: "github"}
}

func (s Settings) Summary() string {
	return fmt.Sprintf("transport=%s db=%s orm=%s pattern=%s layout=%s dev-env=%s ci=%s\nemail verification=%t csrf=%t install=%t git=%t", s.Transport, s.DB, s.ORM, s.Pattern, s.Layout, s.DevEnv, s.CI, !s.NoEmailVerification, !s.NoCSRF, !s.NoInstall, !s.NoGit)
}

// Transports lists the selectable transports, the default first: HTTP with
// gRPC, or HTTP alone.
func Transports() []string {
	return []string{"both", "http"}
}

// DevEnvs lists the selectable development environments, the default first:
// Go on the host, or the application in a Compose container. Both reload
// with Air.
func DevEnvs() []string {
	return []string{"local", "docker"}
}

// ORMs lists the selectable database access options, the default first:
// GORM models, or sqlc queries compiled to typed Go.
func ORMs() []string {
	return []string{"gorm", "sqlc"}
}

// Validate rejects selections outside the available choices. Keep unverified
// layers unavailable until their generated projects work.
func (s Settings) Validate() error {
	defaults := Defaults()
	for _, choice := range []struct {
		name, value string
		available   []string
	}{
		{"transport", s.Transport, Transports()},
		{"db", s.DB, []string{defaults.DB}},
		{"orm", s.ORM, ORMs()},
		{"pattern", s.Pattern, []string{defaults.Pattern}},
		{"layout", s.Layout, []string{defaults.Layout}},
		{"dev-env", s.DevEnv, DevEnvs()},
		{"ci", s.CI, []string{defaults.CI}},
	} {
		if !slices.Contains(choice.available, choice.value) {
			return fmt.Errorf("unsupported --%s selection (available: %s)", choice.name, strings.Join(choice.available, ", "))
		}
	}
	return nil
}
