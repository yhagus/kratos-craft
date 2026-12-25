//go:build unix

// Package browser_test runs the Playwright specs in web/tests against the
// static web build, the built server, the selected database, Redis and
// Mailpit. It fails, never skips, when a web tool is missing.
package browser_test

import (
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// group is a set of specs that runs against an API with settings of its own.
type group struct {
	// name also names the directory in web/test-results that receives the
	// traces and the API log of failed specs.
	name string
	// specs is a regular expression for the paths of the spec files. The run
	// fails when it selects nothing.
	specs string
	// settings override the environment that setup prepares for the API.
	settings []string
}

// groups run in turn, because the web build knows a single API address. Specs
// for the default settings go directly in web/tests. To test other settings,
// put the specs in a directory below it and add a group that selects it.
var groups = []group{
	{name: "default", specs: `web/tests/[^/]+\.spec\.ts$`},
	{name: "csrf-off", specs: `web/tests/(session|registration)\.spec\.ts$`, settings: []string{"CSRF_ENABLED=false"}},
	{name: "verification-off", specs: `web/tests/verification-off/[^/]+\.spec\.ts$`, settings: []string{"EMAIL_VERIFICATION_ENABLED=false"}},
	{name: "short-access-token", specs: `web/tests/short-access-token/[^/]+\.spec\.ts$`, settings: []string{"ACCESS_TOKEN_TTL=3s"}},
}

func TestBrowser(t *testing.T) {
	t.Chdir("../..")
	requireGroups(t)
	a := setup(t)
	for _, g := range groups {
		t.Run(g.name, func(t *testing.T) {
			a.serveAPI(t, g)
			a.runSpecs(t, g)
		})
	}
}

// requireGroups fails for every spec file that no group runs.
func requireGroups(t *testing.T) {
	t.Helper()
	err := filepath.WalkDir("web/tests", func(path string, _ fs.DirEntry, err error) error {
		if err != nil || !strings.HasSuffix(path, ".spec.ts") {
			return err
		}
		if !slices.ContainsFunc(groups, func(g group) bool { return regexp.MustCompile(g.specs).MatchString(path) }) {
			t.Errorf("no group in tests/browser/browser_test.go runs %s", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
