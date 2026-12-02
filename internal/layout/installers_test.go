package layout

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// pipedInstaller is a download piped into a shell: `curl … | sh`, the
// form the Temporal CLI was installed in until PO 2026-12-02. It runs
// whatever the network serves; a tool CI downloads is pinned to a version
// and checked against a recorded hash instead (scripts/install-temporal-cli.sh,
// the gitleaks and git-cliff steps, scripts/ci-local-tools.sh).
var pipedInstaller = regexp.MustCompile(`\b(curl|wget)\b[^|]*\|\s*(sudo\s+)?(ba|da|z|k)?sh\b`)

// TestPipedInstallerPattern pins what pipedInstaller refuses and lets
// through, so TestNoPipedInstallers cannot pass by matching nothing.
func TestPipedInstallerPattern(t *testing.T) {
	for line, want := range map[string]bool{
		"curl -sSf https://temporal.download/cli.sh | sh":         true,
		"wget -qO- https://example.invalid/install |bash":         true,
		"curl -fsSL https://example.invalid/x | sudo sh -s -- -y": true,
		`./scripts/install-temporal-cli.sh >> "$GITHUB_PATH"`:     false,
		`curl -sSfL --retry 3 -o "$work/archive" "$url"`:          false,
		`curl -sSfL "$u" | sha256sum`:                             false,
		`curl -sf "http://localhost:$port/v2/" | jq .`:            false,
	} {
		t.Run(line, func(t *testing.T) {
			if got := pipedInstaller.MatchString(line); got != want {
				t.Errorf("matches: got %v, want %v", got, want)
			}
		})
	}
}

// TestNoPipedInstallers refuses a download piped into a shell in the
// workflows, the Makefile and the scripts: CI and the local gates run only
// pinned, hash-checked downloads (06 §6.5).
func TestNoPipedInstallers(t *testing.T) {
	files := []string{"../../Makefile"}
	for _, root := range []string{"../../.github/workflows", "../../scripts"} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.IsDir() {
				files = append(files, path)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", root, err)
		}
	}
	if len(files) < 10 {
		t.Fatalf("%d files read: the check judged nothing", len(files))
	}
	for _, path := range files {
		for n, line := range lines(t, path) {
			if pipedInstaller.MatchString(line) {
				t.Errorf("%s:%d pipes a download into a shell: pin its version and check its hash instead\n%s", path, n+1, line)
			}
		}
	}
}

func lines(t *testing.T, path string) []string {
	t.Helper()
	b, err := os.ReadFile(path) //nolint:gosec // G304: a file of this repository's own tree, walked above
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return strings.Split(string(b), "\n")
}
