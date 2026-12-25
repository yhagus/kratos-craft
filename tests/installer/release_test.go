//go:build unix

package installer_test

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"

	modv "golang.org/x/mod/module"
	modzip "golang.org/x/mod/zip"
)

const releaseVersion = "1.2.3"

// repoRoot is the installer repository, two levels above this package.
func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return root
}

// buildRelease runs the release build into a fresh directory, as the
// release workflow does before publishing.
func buildRelease(t *testing.T) string {
	t.Helper()
	dist := t.TempDir()
	cmd := exec.Command("sh", filepath.Join(repoRoot(t), "scripts", "release.sh"), releaseVersion, dist)
	cmd.Dir = repoRoot(t)
	if testing.Short() {
		cmd.Env = append(os.Environ(), "TARGETS="+runtime.GOOS+"/"+runtime.GOARCH)
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("release build: %v\n%s", err, out)
	}
	return dist
}

// readChecksums parses checksums.txt into archive name to SHA-256 digest.
func readChecksums(t *testing.T, dist string) map[string]string {
	t.Helper()
	f, err := os.Open(filepath.Join(dist, "checksums.txt"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sums := map[string]string{}
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		digest, name, ok := strings.Cut(scanner.Text(), "  ")
		if !ok {
			t.Fatalf("checksum line %q", scanner.Text())
		}
		sums[name] = digest
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	return sums
}

func sha256File(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// archiveEntries lists the file names in a .tar.gz or .zip release archive.
func archiveEntries(t *testing.T, path string) []string {
	t.Helper()
	var names []string
	if strings.HasSuffix(path, ".zip") {
		r, err := zip.OpenReader(path)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		for _, f := range r.File {
			names = append(names, f.Name)
		}
		return names
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return names
		}
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, h.Name)
	}
}

// install runs install.sh from stdin, as `curl ... | sh -s -- args` does,
// against a download server, without a controlling terminal.
func install(t *testing.T, script, baseURL, bin, dir string, args ...string) (string, error) {
	t.Helper()
	f, err := os.Open(script)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	cmd := exec.Command("sh", append([]string{"-s", "--"}, args...)...)
	cmd.Dir = dir
	cmd.Stdin = f
	cmd.Env = append(installEnv(baseURL, bin), "HOME="+t.TempDir())
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// installEnv points install.sh at a local download server and denies the
// Go toolchain network access, so rendering must work offline.
func installEnv(baseURL, bin string) []string {
	return []string{
		"PATH=" + os.Getenv("PATH"),
		"KRATOS_CRAFT_DOWNLOAD_URL=" + baseURL,
		"KRATOS_CRAFT_INSTALL_DIR=" + bin,
		"GOPROXY=off",
		"GOFLAGS=-mod=mod",
		"HTTPS_PROXY=http://127.0.0.1:9",
		"HTTP_PROXY=http://127.0.0.1:9",
	}
}

func TestRelease(t *testing.T) {
	dist, version := os.Getenv("KRATOS_CRAFT_DIST"), os.Getenv("KRATOS_CRAFT_VERSION")
	if dist == "" {
		dist, version = buildRelease(t), releaseVersion
	} else if version == "" {
		t.Fatal("KRATOS_CRAFT_DIST requires KRATOS_CRAFT_VERSION")
	}
	script := filepath.Join(repoRoot(t), "install.sh")
	host := "kratos-craft_" + runtime.GOOS + "_" + runtime.GOARCH + ".tar.gz"

	t.Run("checksummed archives", func(t *testing.T) {
		sums := readChecksums(t, dist)
		var names []string
		for name := range sums {
			names = append(names, name)
		}
		slices.Sort(names)
		want := []string{
			"kratos-craft_darwin_amd64.tar.gz", "kratos-craft_darwin_arm64.tar.gz",
			"kratos-craft_linux_amd64.tar.gz", "kratos-craft_linux_arm64.tar.gz",
			"kratos-craft_windows_amd64.zip", "kratos-craft_windows_arm64.zip",
		}
		if testing.Short() {
			want = []string{host}
		}
		if !slices.Equal(names, want) {
			t.Fatalf("checksums.txt lists %q, want %q", names, want)
		}
		for name, digest := range sums {
			if got := sha256File(t, filepath.Join(dist, name)); got != digest {
				t.Errorf("sha256 %s = %s, checksums.txt says %s", name, got, digest)
			}
			binary := "kratos-craft"
			if strings.Contains(name, "windows") {
				binary += ".exe"
			}
			entries := archiveEntries(t, filepath.Join(dist, name))
			for _, file := range []string{binary, "LICENSE", "NOTICE", "THIRD_PARTY_NOTICES"} {
				if !slices.Contains(entries, file) {
					t.Errorf("%s holds %q, missing %s", name, entries, file)
				}
			}
		}
		notices, err := os.ReadFile(filepath.Join(dist, "THIRD_PARTY_NOTICES"))
		if err != nil {
			t.Fatal(err)
		}
		for _, module := range []string{"github.com/spf13/cobra", "charm.land/huh/v2", "Apache License"} {
			if !strings.Contains(string(notices), module) {
				t.Errorf("THIRD_PARTY_NOTICES lacks %s", module)
			}
		}
	})

	t.Run("install verifies and renders offline", func(t *testing.T) {
		server := httptest.NewServer(http.FileServer(http.Dir(dist)))
		defer server.Close()
		bin, dir := t.TempDir(), t.TempDir()
		out, err := install(t, script, server.URL, bin, dir, "billing", "--yes", "--no-install", "--no-git")
		if err != nil {
			t.Fatalf("install: %v\n%s", err, out)
		}
		reported, err := exec.Command(filepath.Join(bin, "kratos-craft"), "--version").Output()
		if err != nil || strings.TrimSpace(string(reported)) != "kratos-craft version "+version {
			t.Errorf("kratos-craft --version = %q, %v, want version %s", reported, err, version)
		}
		readme, err := os.ReadFile(filepath.Join(dir, "billing", "README.md"))
		if err != nil {
			t.Fatalf("unattended creation: %v\n%s", err, out)
		}
		if !strings.Contains(string(readme), "kratos-craft version "+version+" ") {
			t.Errorf("README.md lacks installer version %s:\n%.300s", version, readme)
		}

		// A project with every option is complete without network access, Git,
		// Node.js or anything else on PATH: the web package has each file that
		// Git keeps, dotfiles and licenses included, and nothing that a
		// developer's install or build left beside them.
		shop := filepath.Join(dir, "shop")
		create(t, filepath.Join(bin, "kratos-craft"), shop, "--type", "fullstack", "--unit-tests", "--guide", "claude-code")
		listed, err := exec.Command("git", "-C", webSource, "ls-files", "--cached", "--others", "--exclude-standard").Output()
		if err != nil {
			t.Fatal(err)
		}
		sources := strings.Fields(string(listed))
		slices.Sort(sources)
		web := snapshot(t, filepath.Join(shop, "web"))
		if got := slices.Sorted(maps.Keys(web)); !slices.Equal(got, sources) {
			t.Errorf("the archive holds the web files %q, want %q", got, sources)
		}
		for _, name := range sources {
			if web[name] != projectFile(t, webSource, name) {
				t.Errorf("the archive changes web/%s", name)
			}
		}
		for name, want := range map[string]string{
			"LICENSE": "MIT License", "web/app/components/ui/LICENSE": "MIT License", "web/.gitignore": "node_modules/", "web/pnpm-lock.yaml": "lockfileVersion:",
			"CLAUDE.md": "@AGENTS.md\n", "internal/biz/role_test.go": "package biz",
		} {
			if !strings.Contains(projectFile(t, shop, name), want) {
				t.Errorf("%s lacks %q", name, want)
			}
		}
	})

	t.Run("install rejects a tampered download", func(t *testing.T) {
		tampered := t.TempDir()
		for _, name := range []string{"checksums.txt", host} {
			data, err := os.ReadFile(filepath.Join(dist, name))
			if err != nil {
				t.Fatal(err)
			}
			if name == host {
				data = append(data, 0)
			}
			if err := os.WriteFile(filepath.Join(tampered, name), data, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		server := httptest.NewServer(http.FileServer(http.Dir(tampered)))
		defer server.Close()
		bin, dir := t.TempDir(), t.TempDir()
		out, err := install(t, script, server.URL, bin, dir, "billing", "--yes", "--no-install", "--no-git")
		if err == nil || !strings.Contains(out, "checksum") {
			t.Errorf("install of a tampered archive: %v\n%s", err, out)
		}
		for _, path := range []string{filepath.Join(bin, "kratos-craft"), filepath.Join(dir, "billing")} {
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Errorf("%s exists after a rejected download: %v", path, err)
			}
		}
	})

	t.Run("piped installer runs the wizard on the terminal", func(t *testing.T) {
		server := httptest.NewServer(http.FileServer(http.Dir(dist)))
		defer server.Close()
		bin, dir := t.TempDir(), t.TempDir()
		var env []string
		for _, v := range append(installEnv(server.URL, bin), "HOME="+dir, "TERM=xterm-256color", "NO_COLOR=1") {
			env = append(env, "'"+v+"'")
		}
		launcher := `env -i ` + strings.Join(env, " ") + ` sh -s -- shop --module example.org/team/shop ` +
			`--no-csrf=false --no-email-verification=false --no-install --no-git < "$1"`
		out, err := dialogue(t, dir, []string{"sh", "-c", launcher, "install", script},
			customize, apiOnly, response{"Transport", "\r"}, response{"Database", "\r"}, response{"Pattern", "\r"}, response{"Layout", "\r"},
			response{"Development environment", "\r"}, response{"CI provider", "\r"}, response{"Add unit tests?", "\r"}, noGuide,
			response{"Create project?", "y"})
		if err != nil || !strings.Contains(out, "module example.org/team/shop") {
			t.Fatalf("piped wizard: %v %q", err, out)
		}
		if _, err := os.Stat(filepath.Join(dir, "shop", "go.mod")); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("bare piped installer starts the wizard on the terminal", func(t *testing.T) {
		server := httptest.NewServer(http.FileServer(http.Dir(dist)))
		defer server.Close()
		bin, dir := t.TempDir(), t.TempDir()
		var env []string
		for _, v := range append(installEnv(server.URL, bin), "HOME="+dir, "TERM=xterm-256color", "NO_COLOR=1") {
			env = append(env, "'"+v+"'")
		}
		launcher := `env -i ` + strings.Join(env, " ") + ` sh -s < "$1"`
		out, err := dialogue(t, dir, []string{"sh", "-c", launcher, "install", script},
			response{"Project directory", "\r"}, response{"Module path", "\x15example.org/team/cart\r"},
			customize, apiOnly, response{"Transport", "\r"}, response{"Database", "\r"}, response{"Pattern", "\r"}, response{"Layout", "\r"},
			response{"Development environment", "\r"}, response{"CI provider", "\r"}, response{"Add unit tests?", "\r"}, noGuide,
			response{"Require email verification?", "\r"}, response{"Enable CSRF checks?", "\r"},
			response{"Install dependencies?", "n"}, response{"Initialize Git?", "n"},
			response{"Create project?", "y"})
		if err != nil || !strings.Contains(out, "module example.org/team/cart") {
			t.Fatalf("bare piped wizard: %v %q", err, out)
		}
		if _, err := os.Stat(filepath.Join(dir, "kratos-api", "go.mod")); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("bare installer only installs without a terminal or when told to", func(t *testing.T) {
		server := httptest.NewServer(http.FileServer(http.Dir(dist)))
		defer server.Close()
		bin, dir := t.TempDir(), t.TempDir()
		out, err := install(t, script, server.URL, bin, dir)
		if err != nil || strings.Contains(out, "--yes") {
			t.Fatalf("bare install without a terminal: %v\n%s", err, out)
		}
		if _, err := os.Stat(filepath.Join(bin, "kratos-craft")); err != nil {
			t.Fatal(err)
		}

		bin = t.TempDir()
		var env []string
		for _, v := range append(installEnv(server.URL, bin), "HOME="+dir, "KRATOS_CRAFT_NO_WIZARD=1") {
			env = append(env, "'"+v+"'")
		}
		launcher := `env -i ` + strings.Join(env, " ") + ` sh -s < "$1"`
		out, err = dialogue(t, dir, []string{"sh", "-c", launcher, "install", script})
		if err != nil || strings.Contains(out, "Project directory") {
			t.Fatalf("bare install with KRATOS_CRAFT_NO_WIZARD=1: %v %q", err, out)
		}
		if _, err := os.Stat(filepath.Join(bin, "kratos-craft")); err != nil {
			t.Fatal(err)
		}
	})
}

// TestGoInstall installs a tagged version with go install from a local
// module proxy, as `go install ...@v1.2.3` does from the module mirror,
// and expects the binary to report that version without link flags.
func TestGoInstall(t *testing.T) {
	const module = "github.com/yhagus/kratos-craft"
	proxy := t.TempDir()
	dir := filepath.Join(proxy, module, "@v")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	version := module + "@v" + releaseVersion
	zipFile, err := os.Create(filepath.Join(dir, "v"+releaseVersion+".zip"))
	if err != nil {
		t.Fatal(err)
	}
	if err := modzip.CreateFromDir(zipFile, modv.Version{Path: module, Version: "v" + releaseVersion}, repoRoot(t)); err != nil {
		t.Fatal(err)
	}
	if err := zipFile.Close(); err != nil {
		t.Fatal(err)
	}
	gomod, err := os.ReadFile(filepath.Join(repoRoot(t), "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	info := `{"Version":"v` + releaseVersion + `","Time":"2026-01-01T00:00:00Z"}`
	for name, data := range map[string][]byte{"v" + releaseVersion + ".mod": gomod, "v" + releaseVersion + ".info": []byte(info), "list": []byte("v" + releaseVersion + "\n")} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	modcache, err := exec.Command("go", "env", "GOMODCACHE").Output()
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	cmd := exec.Command("go", "install", module+"/cmd/kratos-craft@v"+releaseVersion)
	cmd.Dir = t.TempDir()
	// Dependencies come from the developer's module cache, so no network is
	// used, into a private one, so the fake release never enters theirs.
	cmd.Env = append(os.Environ(), "GOBIN="+bin, "GOFLAGS=-modcacherw", "GOWORK=off", "GOSUMDB=off",
		"GOMODCACHE="+t.TempDir(),
		"GOPROXY=file://"+proxy+",file://"+filepath.Join(strings.TrimSpace(string(modcache)), "cache", "download"))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go install %s: %v\n%s", version, err, out)
	}
	out, err := exec.Command(filepath.Join(bin, "kratos-craft"), "--version").Output()
	if err != nil || strings.TrimSpace(string(out)) != "kratos-craft version "+releaseVersion {
		t.Fatalf("kratos-craft --version = %q, %v, want version %s", out, err, releaseVersion)
	}
}

// TestReleaseNotes extracts the CHANGELOG.md section the release workflow
// publishes for a tag, and refuses a version without notes.
func TestReleaseNotes(t *testing.T) {
	changelog := filepath.Join(t.TempDir(), "CHANGELOG.md")
	text := "# Changelog\n\n## [Unreleased]\n\n## [1.2.3] - 2026-12-01\n\n### Fixed\n\n- Keep existing .env files.\n\n## [1.2.2] - 2026-11-01\n\n- Older.\n\n[1.2.3]: https://example.org/v1.2.3\n"
	if err := os.WriteFile(changelog, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	notes := func(version string) (string, error) {
		out, err := exec.Command("sh", filepath.Join(repoRoot(t), "scripts", "release-notes.sh"), version, changelog).Output()
		return string(out), err
	}
	got, err := notes("1.2.3")
	if want := "### Fixed\n\n- Keep existing .env files.\n"; err != nil || got != want {
		t.Errorf("release-notes.sh 1.2.3 = %q, %v, want %q", got, err, want)
	}
	for _, version := range []string{"1.2.4", "Unreleased"} {
		if got, err := notes(version); err == nil {
			t.Errorf("release-notes.sh %s = %q, want an error", version, got)
		}
	}
}

// Before a release, the pinned Node.js must be the latest patch of the
// newest LTS line, whatever newer Current or older LTS versions exist.
func TestReleaseChecksNode(t *testing.T) {
	const header = "version\tdate\tfiles\tnpm\tv8\tuv\tzlib\topenssl\tmodules\tlts\tsecurity\n"
	row := func(version, lts string) string {
		return version + "\t2027-01-05\tsrc\t1\t1\t1\t1\t1\t1\t" + lts + "\tfalse\n"
	}
	web := t.TempDir()
	pin := func(nvmrc, engine string) {
		t.Helper()
		for name, body := range map[string]string{
			".nvmrc":       nvmrc + "\n",
			"package.json": `{"engines": {` + "\n    \"node\": \"" + engine + "\",\n    \"pnpm\": \"12.30.1\"\n}}\n",
		} {
			if err := os.WriteFile(filepath.Join(web, name), []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	check := func(index string) (string, error) {
		t.Helper()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, index) }))
		defer server.Close()
		cmd := exec.Command("sh", filepath.Join(repoRoot(t), "scripts", "check-node.sh"), web)
		cmd.Env = append(os.Environ(), "NODE_INDEX="+server.URL)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	// The index is ordered by date, so an older line can come first.
	index := header + row("v24.99.0", "Krypton") + row("v27.4.0", "-") + row("v26.9.1", "Iron") + row("v26.10.2", "Iron")
	pin("26.10.2", "26.10.2")
	if out, err := check(index); err != nil {
		t.Errorf("rejected the latest LTS patch: %v %s", err, out)
	}
	pin("26.9.1", "26.9.1")
	if out, err := check(index); err == nil || !strings.Contains(out, "26.10.2") || !strings.Contains(out, "26.9.1") {
		t.Errorf("an outdated patch must fail and name both versions: %v %s", err, out)
	}
	pin("26.10.2", "26.9.1")
	if out, err := check(index); err == nil || !strings.Contains(out, "package.json") {
		t.Errorf("pins that disagree must fail: %v %s", err, out)
	}
	pin("26.10.2", "26.10.2")
	if out, err := check("<html>maintenance</html>\n"); err == nil {
		t.Errorf("an unreadable index passed: %s", out)
	}
}
