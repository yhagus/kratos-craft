package options

import (
	"fmt"
	"net/url"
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

// Patterns lists the selectable application patterns, the default first:
// Standard use cases, or CQRS with dedicated command and query handlers.
func Patterns() []string {
	return []string{"standard", "cqrs"}
}

// Layouts lists the selectable package layouts, the default first: packages
// grouped by layer (biz, data, service), or by feature with the domain in
// internal/user and its data and service subpackages.
func Layouts() []string {
	return []string{"layer", "feature"}
}

// CIs lists the selectable pipeline providers, the default first: GitHub
// Actions, GitLab CI/CD, or no pipeline.
func CIs() []string {
	return []string{"github", "gitlab", "none"}
}

// CIFromRemote infers the pipeline provider from a Git remote URL: GitLab
// for a host whose name mentions gitlab, otherwise the default, GitHub
// Actions.
func CIFromRemote(remote string) string {
	var host string
	if u, err := url.Parse(remote); err == nil && u.Host != "" {
		host = u.Hostname()
	} else if _, after, ok := strings.Cut(remote, "@"); ok {
		// An scp-like address: git@host:path.
		host, _, _ = strings.Cut(after, ":")
	} else {
		// A local path or another scp-like address.
		host, _, _ = strings.Cut(remote, ":")
	}
	if strings.Contains(strings.ToLower(host), "gitlab") {
		return "gitlab"
	}
	return Defaults().CI
}

// Pairing is a database with the data access option that reaches it.
type Pairing struct{ DB, ORM string }

// Pairings lists the selectable persistence pairings, the default first.
func Pairings() []Pairing {
	return []Pairing{{DB: "postgres", ORM: "gorm"}, {DB: "mysql", ORM: "gorm"}, {DB: "postgres", ORM: "sqlc"}, {DB: "mysql", ORM: "sqlc"}, {DB: "mongodb", ORM: "mongo-driver"}}
}

// SoleORM returns the data access option of db when it is db's only one, so
// selecting the database alone completes the pairing.
func SoleORM(db string) (string, bool) {
	var orms []string
	for _, p := range Pairings() {
		if p.DB == db {
			orms = append(orms, p.ORM)
		}
	}
	if len(orms) != 1 {
		return "", false
	}
	return orms[0], true
}

// Validate rejects selections outside the available choices. Keep unverified
// layers unavailable until their generated projects work.
func (s Settings) Validate() error {
	var dbs, orms []string
	for _, p := range Pairings() {
		if !slices.Contains(dbs, p.DB) {
			dbs = append(dbs, p.DB)
		}
		if !slices.Contains(orms, p.ORM) {
			orms = append(orms, p.ORM)
		}
	}
	for _, choice := range []struct {
		name, value string
		available   []string
	}{
		{"transport", s.Transport, Transports()},
		{"db", s.DB, dbs},
		{"orm", s.ORM, orms},
		{"pattern", s.Pattern, Patterns()},
		{"layout", s.Layout, Layouts()},
		{"dev-env", s.DevEnv, DevEnvs()},
		{"ci", s.CI, CIs()},
	} {
		if !slices.Contains(choice.available, choice.value) {
			return fmt.Errorf("unsupported --%s selection (available: %s)", choice.name, strings.Join(choice.available, ", "))
		}
	}
	if !slices.Contains(Pairings(), Pairing{DB: s.DB, ORM: s.ORM}) {
		return fmt.Errorf("unsupported --db %s with --orm %s", s.DB, s.ORM)
	}
	return nil
}
