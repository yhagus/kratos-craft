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

// Choice is a selectable value with the label the wizard shows for it.
type Choice[T comparable] struct {
	Value T
	Label string
}

func values[T comparable](choices []Choice[T]) []T {
	vs := make([]T, len(choices))
	for i, c := range choices {
		vs[i] = c.Value
	}
	return vs
}

// TransportChoices lists the selectable transports, the default first: HTTP
// with gRPC, or HTTP alone.
func TransportChoices() []Choice[string] {
	return []Choice[string]{{"both", "HTTP and gRPC"}, {"http", "HTTP only"}}
}

// Transports lists the values of TransportChoices.
func Transports() []string { return values(TransportChoices()) }

// DevEnvChoices lists the selectable development environments, the default
// first: Go on the host, or the application in a Compose container. Both
// reload with Air.
func DevEnvChoices() []Choice[string] {
	return []Choice[string]{{"local", "Local Go with Air"}, {"docker", "Docker Compose with Air"}}
}

// DevEnvs lists the values of DevEnvChoices.
func DevEnvs() []string { return values(DevEnvChoices()) }

// PatternChoices lists the selectable application patterns, the default
// first: Standard use cases, or CQRS with dedicated command and query
// handlers.
func PatternChoices() []Choice[string] {
	return []Choice[string]{{"standard", "Standard use cases"}, {"cqrs", "CQRS command and query handlers"}}
}

// Patterns lists the values of PatternChoices.
func Patterns() []string { return values(PatternChoices()) }

// LayoutChoices lists the selectable package layouts, the default first:
// packages grouped by layer (biz, data, service), or by feature with the
// domain in internal/user and its data and service subpackages.
func LayoutChoices() []Choice[string] {
	return []Choice[string]{{"layer", "Layer-first (biz, data, service)"}, {"feature", "Feature-first (internal/user)"}}
}

// Layouts lists the values of LayoutChoices.
func Layouts() []string { return values(LayoutChoices()) }

// CIChoices lists the selectable pipeline providers, the default first:
// GitHub Actions, GitLab CI/CD, or no pipeline.
func CIChoices() []Choice[string] {
	return []Choice[string]{{"github", "GitHub Actions"}, {"gitlab", "GitLab CI/CD"}, {"none", "No pipeline"}}
}

// CIs lists the values of CIChoices.
func CIs() []string { return values(CIChoices()) }

// CIFromRemote infers the pipeline provider from a Git remote URL: GitLab
// for a host whose name mentions gitlab, otherwise the default, GitHub
// Actions.
func CIFromRemote(remote string) string {
	if host, _ := parseRemote(remote); strings.Contains(strings.ToLower(host), "gitlab") {
		return "gitlab"
	}
	return Defaults().CI
}

// ModuleFromRemote returns the module path a Git remote URL names, host and
// repository path without a .git suffix, or "" when the remote is a local
// path. The result is not validated as a module path.
func ModuleFromRemote(remote string) string {
	_, module := parseRemote(remote)
	return module
}

// parseRemote splits a Git remote URL into its host and the module path it
// names. A local path yields no module path.
func parseRemote(remote string) (host, module string) {
	if u, err := url.Parse(remote); err == nil && u.Hostname() != "" {
		host, module = u.Hostname(), u.Hostname()+u.Path
	} else if _, after, ok := strings.Cut(remote, "@"); ok {
		// An scp-like address: git@host:path.
		host, _, _ = strings.Cut(after, ":")
		module = strings.Replace(after, ":", "/", 1)
	} else {
		// A local path or another scp-like address.
		host, _, _ = strings.Cut(remote, ":")
	}
	return host, strings.TrimSuffix(strings.TrimSuffix(module, "/"), ".git")
}

// Pairing is a database with the data access option that reaches it.
type Pairing struct{ DB, ORM string }

// PairingChoices lists the selectable persistence pairings, the default
// first.
func PairingChoices() []Choice[Pairing] {
	return []Choice[Pairing]{
		{Pairing{DB: "postgres", ORM: "gorm"}, "PostgreSQL with GORM"},
		{Pairing{DB: "mysql", ORM: "gorm"}, "MySQL with GORM"},
		{Pairing{DB: "postgres", ORM: "sqlc"}, "PostgreSQL with sqlc"},
		{Pairing{DB: "mysql", ORM: "sqlc"}, "MySQL with sqlc"},
		{Pairing{DB: "mongodb", ORM: "mongo-driver"}, "MongoDB with the official driver"},
	}
}

// Pairings lists the values of PairingChoices.
func Pairings() []Pairing { return values(PairingChoices()) }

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

// Relational reports whether the selected database speaks SQL and shares the
// Goose migrations of the other relational ones.
func (s Settings) Relational() bool { return s.DB != "mongodb" }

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
