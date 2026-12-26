//go:build unix

package installer_test

import (
	"crypto/rand"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/yhagus/kratos-craft/tests/support"
)

// The production image of the web application serves the static build as a host
// for it has to. Links into the application open directly, with the API address
// given to make web-image, and the token of an emailed link stays out of the log.
func TestWebImage(t *testing.T) {
	requireDocker(t)
	dir := filepath.Join(t.TempDir(), "shop")
	// This Dockerfile has the development stage as well.
	create(t, support.BuildInstaller(t), dir, "--type", "fullstack", "--dev-env", "docker")
	const api, token = "https://api.acme.internal", "emailed-secret-42"
	// The settings of a developer stay on their machine.
	if err := os.WriteFile(filepath.Join(dir, "web/.env"), []byte("NUXT_PUBLIC_API_BASE_URL=http://developer.internal:8000\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	image := "kratos-craft-web:" + strings.ToLower(rand.Text())
	name := strings.ReplaceAll(image, ":", "-")
	t.Cleanup(func() { exec.Command("docker", "rmi", "-f", image).Run() })
	build := exec.Command("make", "web-image", "WEB_IMAGE="+image)
	build.Dir, build.Env = dir, append(os.Environ(), "NUXT_PUBLIC_API_BASE_URL="+api)
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("make web-image: %v\n%s", err, failureExcerpt(out))
	}
	docker(t, dir, "run", "-d", "--name", name, "-p", "127.0.0.1::8080", image)
	t.Cleanup(func() { exec.Command("docker", "rm", "-f", name).Run() })
	base := "http://" + strings.TrimSpace(docker(t, dir, "port", name, "8080"))
	waitStatus(t, base, http.StatusOK, time.Minute)

	// request does not follow a redirect, which could drop the query string.
	client := http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	request := func(path string) (body string, status int, cache string) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, base+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Referer", base+"/reset-password?token="+token)
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		return string(data), res.StatusCode, res.Header.Get("Cache-Control")
	}
	var script string
	for _, path := range []string{"/", "/verify-email?token=" + token, "/verify-email/?token=" + token} {
		page, status, cache := request(path)
		if status != http.StatusOK || !strings.Contains(page, `apiBaseUrl:"`+api+`"`) {
			t.Errorf("GET %s = %d without the application for %s: %s", path, status, api, page)
		}
		if cache != "no-cache" {
			t.Errorf("GET %s has Cache-Control %q, so a browser can keep the page of an earlier release", path, cache)
		}
		script = regexp.MustCompile(`/_nuxt/[\w-]+\.js`).FindString(page)
	}
	if body, status, cache := request(script); script == "" || status != http.StatusOK || strings.Contains(body, "<html") || !strings.Contains(cache, "immutable") {
		t.Errorf("GET %q = %d with Cache-Control %q: %.200s", script, status, cache, body)
	}
	if _, status, cache := request("/_nuxt/builds/latest.json"); status != http.StatusOK || cache != "no-cache" {
		t.Errorf("the name of the current build: %d with Cache-Control %q", status, cache)
	}
	// A page of an earlier release asks for a script that is gone.
	if body, status, _ := request("/_nuxt/missing.js"); status != http.StatusNotFound {
		t.Errorf("a missing script = %d %s, want 404", status, body)
	}

	if user := strings.TrimSpace(docker(t, dir, "exec", name, "id", "-u")); user == "0" {
		t.Error("the web server runs as root")
	}
	var log string
	waitFor(t, "the last request in the log", func() bool {
		out, err := exec.Command("docker", "logs", name).CombinedOutput()
		log = string(out)
		return err == nil && strings.Contains(log, "/_nuxt/missing.js")
	})
	if !strings.Contains(log, "GET /verify-email ") || strings.Contains(log, token) {
		t.Errorf("want each address in the log, without its query string or the referrer:\n%s", log)
	}
}
