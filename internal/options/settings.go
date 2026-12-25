package options

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
)

type Settings struct {
	// Type is the project type: the API alone, or with a web application.
	Type                                            string
	Transport, DB, ORM, Pattern, Layout, DevEnv, CI string
	// Guide is the coding assistant the project carries instructions for.
	Guide string
	// UnitTests adds supplementary unit tests to the mandatory feature suite.
	UnitTests                                     bool
	NoEmailVerification, NoCSRF, NoInstall, NoGit bool
}

func Defaults() Settings {
	return Settings{Type: "api", Transport: "both", DB: "postgres", ORM: "gorm", Pattern: "standard", Layout: "layer", DevEnv: "local", CI: "github", Guide: "none"}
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

// TypeChoices lists the selectable project types, the default first: the API
// alone, or the same API with a separate web application in web/.
func TypeChoices() []Choice[string] {
	return []Choice[string]{{"api", "API only"}, {"fullstack", "Fullstack"}}
}

// Types lists the values of TypeChoices.
func Types() []string { return values(TypeChoices()) }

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

// GuideChoices lists the selectable Project Guides, the default first: no
// guide, or instructions, an agent and skills for Claude Code.
func GuideChoices() []Choice[string] {
	return []Choice[string]{{"none", "None"}, {"claude-code", "Claude Code"}}
}

// Guides lists the values of GuideChoices.
func Guides() []string { return values(GuideChoices()) }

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

// CompatiblePairings lists the pairings that use db and orm, the default for
// that selection first. An empty db or orm accepts any.
func CompatiblePairings(db, orm string) []Choice[Pairing] {
	var compatible []Choice[Pairing]
	for _, c := range PairingChoices() {
		if (db == "" || c.Value.DB == db) && (orm == "" || c.Value.ORM == orm) {
			compatible = append(compatible, c)
		}
	}
	return compatible
}

// Relational reports whether the selected database speaks SQL and shares the
// Goose migrations of the other relational ones.
func (s Settings) Relational() bool { return s.DB != "mongodb" }

// Fullstack reports whether the project includes the web application.
func (s Settings) Fullstack() bool { return s.Type == "fullstack" }

// DatabaseChoices lists the selectable databases, the default first, each
// paired with orm or, when orm is empty, with its default data access option.
// Databases that orm cannot reach are left out. An empty db accepts any.
func DatabaseChoices(db, orm string) []Choice[Pairing] {
	var databases []Choice[Pairing]
	for _, d := range []Choice[string]{{"postgres", "PostgreSQL"}, {"mysql", "MySQL"}, {"mongodb", "MongoDB"}} {
		if db != "" && d.Value != db {
			continue
		}
		if pairings := CompatiblePairings(d.Value, orm); len(pairings) > 0 {
			databases = append(databases, Choice[Pairing]{pairings[0].Value, d.Label})
		}
	}
	return databases
}

// selection is a setting with the values it accepts.
type selection struct {
	name, value string
	available   []string
}

// selections lists the settings chosen from fixed values, named after their
// flags. Validate checks each one and Summary shows it.
func (s Settings) selections() []selection {
	var dbs, orms []string
	for _, p := range Pairings() {
		if !slices.Contains(dbs, p.DB) {
			dbs = append(dbs, p.DB)
		}
		if !slices.Contains(orms, p.ORM) {
			orms = append(orms, p.ORM)
		}
	}
	return []selection{
		{"type", s.Type, Types()},
		{"transport", s.Transport, Transports()},
		{"db", s.DB, dbs},
		{"orm", s.ORM, orms},
		{"pattern", s.Pattern, Patterns()},
		{"layout", s.Layout, Layouts()},
		{"dev-env", s.DevEnv, DevEnvs()},
		{"ci", s.CI, CIs()},
		{"guide", s.Guide, Guides()},
	}
}

// Summary describes the resolved settings: the selections on one line and the
// switches on the next.
func (s Settings) Summary() string {
	var chosen []string
	for _, c := range s.selections() {
		chosen = append(chosen, c.name+"="+c.value)
	}
	return fmt.Sprintf("%s\nunit tests=%t email verification=%t csrf=%t install=%t git=%t", strings.Join(chosen, " "), s.UnitTests, !s.NoEmailVerification, !s.NoCSRF, !s.NoInstall, !s.NoGit)
}

// Validate rejects selections outside the available choices. Keep unverified
// layers unavailable until their generated projects work.
func (s Settings) Validate() error {
	for _, choice := range s.selections() {
		if !slices.Contains(choice.available, choice.value) {
			return fmt.Errorf("unsupported --%s selection (available: %s)", choice.name, strings.Join(choice.available, ", "))
		}
	}
	if !slices.Contains(Pairings(), Pairing{DB: s.DB, ORM: s.ORM}) {
		return fmt.Errorf("unsupported --db %s with --orm %s", s.DB, s.ORM)
	}
	return nil
}
