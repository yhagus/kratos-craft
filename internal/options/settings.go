package options

import "fmt"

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

// Keep unverified layers unavailable until their generated projects work.
func (s Settings) Validate() error {
	defaults := Defaults()
	for _, choice := range []struct{ name, value, available string }{
		{"transport", s.Transport, defaults.Transport},
		{"db", s.DB, defaults.DB},
		{"orm", s.ORM, defaults.ORM},
		{"pattern", s.Pattern, defaults.Pattern},
		{"layout", s.Layout, defaults.Layout},
		{"dev-env", s.DevEnv, defaults.DevEnv},
		{"ci", s.CI, defaults.CI},
	} {
		if choice.value != choice.available {
			return fmt.Errorf("unsupported --%s selection (available: %s)", choice.name, choice.available)
		}
	}
	return nil
}
