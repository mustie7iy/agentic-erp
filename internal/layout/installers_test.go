package layout

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// download names a command that fetches from the network.
var download = regexp.MustCompile(`\b(curl|wget)\b`)

// shells are the interpreters a download must never be piped into.
var shells = map[string]bool{"sh": true, "bash": true, "dash": true, "zsh": true, "ksh": true, "ash": true, "fish": true}

// substituted is a download a shell runs without a pipe: as a command
// substitution (`sh -c "$(curl …)"`) or a process substitution
// (`bash <(curl …)`).
var substituted = regexp.MustCompile(`\b(` + strings.Join(slices.Sorted(maps.Keys(shells)), "|") + `)\b[^|;&]*(\$\(|<\(|` + "`" + `)\s*(curl|wget)\b`)

// optionArgs are the options of sudo (short and long) and env that take
// the next word as their argument, so that word is not the program
// (`sudo -u root sh`, `sudo --user root sh`, `env -u NAME sh`).
var optionArgs = map[string]bool{"-u": true, "-g": true, "-C": true, "-h": true, "-p": true, "-U": true, "-r": true, "-t": true, "-D": true,
	"--user": true, "--group": true, "--prompt": true, "--chdir": true, "--close-from": true, "--host": true, "--role": true, "--type": true,
	"--other-user": true, "--unset": true}

// pipesDownloadIntoShell reports whether a command line pipes a download
// into a shell: `curl … | sh`, the form the Temporal CLI was installed in
// until PO 2026-12-02. That runs whatever the network serves; a tool CI
// downloads is pinned to a version and checked against a recorded hash
// instead (scripts/install-temporal-cli.sh, the gitleaks and git-cliff
// steps, scripts/ci-local-tools.sh). Every stage of the pipeline after
// the download is judged, not only the next one, so `| tee x | sh` is
// caught; a stage's command is judged by its base name, past `sudo` or
// `env` and their options, so `| /bin/sh` and `| sudo -E bash` are too.
// `||` ends a pipeline: what runs after it reads no download. A download
// a shell runs through a command or process substitution is caught too.
func pipesDownloadIntoShell(line string) bool {
	if substituted.MatchString(line) {
		return true
	}
	at := download.FindStringIndex(line)
	if at == nil {
		return false
	}
	for _, list := range strings.Split(line[at[0]:], "||") {
		stages := strings.Split(list, "|")
		for _, stage := range stages[1:] {
			if shells[command(stage)] {
				return true
			}
		}
	}
	return false
}

// command is the base name of the program a pipeline stage runs, past
// `sudo` and `env`, their options (with the argument of those that take
// one, optionArgs) and env's assignments.
func command(stage string) string {
	words := strings.Fields(stage)
	for len(words) > 0 {
		w := words[0]
		if w != "sudo" && w != "env" && !strings.HasPrefix(w, "-") && !strings.Contains(w, "=") {
			return filepath.Base(w)
		}
		words = words[1:]
		if optionArgs[w] && len(words) > 0 {
			words = words[1:]
		}
	}
	return ""
}

// TestPipedInstallerPattern pins what pipesDownloadIntoShell refuses and
// lets through, every way round it the reviews of temporalpin and of
// batch 107F found included, so TestNoPipedInstallers cannot pass by
// matching nothing.
func TestPipedInstallerPattern(t *testing.T) {
	for _, c := range []struct {
		name, line string
		want       bool
	}{
		{"curl into sh", "curl -sSf https://temporal.download/cli.sh | sh", true},
		{"wget into bash", "wget -qO- https://example.invalid/install |bash", true},
		{"into sudo sh", "curl -fsSL https://example.invalid/x | sudo sh -s -- -y", true},
		{"into a shell by path", "curl -fsSL https://example.invalid/x | /bin/sh", true},
		{"into sudo with options", "curl -fsSL https://example.invalid/x | sudo -E bash", true},
		{"through tee", "curl -fsSL https://example.invalid/x | tee x | sh", true},
		{"into env", "curl -fsSL https://example.invalid/x | env A=1 bash -s", true},
		{"into sudo as another user", "curl -fsSL https://example.invalid/x | sudo -u root sh", true},
		{"into sudo with a long option", "curl -fsSL https://example.invalid/x | sudo --user root sh", true},
		{"into env unsetting a name", "curl -fsSL https://example.invalid/x | env -u HOME sh", true},
		{"ash through a command substitution", `ash -c "$(curl -fsSL https://example.invalid/x)"`, true},
		{"a command substitution", `sh -c "$(curl -fsSL https://example.invalid/x)"`, true},
		{"a process substitution", "bash <(curl -fsSL https://example.invalid/x)", true},
		{"a backquoted substitution", "sh -c \"`wget -qO- https://example.invalid/x`\"", true},
		{"after a line continuation", joined([]string{`curl -fsSL \`, `  https://example.invalid/x \`, `  | sh`})[0], true},
		{"the pinned installer", `./scripts/install-temporal-cli.sh >> "$GITHUB_PATH"`, false},
		{"into a file", `curl -sSfL --retry 3 -o "$work/archive" "$url"`, false},
		{"into a hash", `curl -sSfL "$u" | sha256sum`, false},
		{"into jq", `curl -sf "http://localhost:$port/v2/" | jq .`, false},
		{"a fallback after ||", `curl -sf "$u" -o f || sh -c 'echo failed'`, false},
		{"a shell piped without a download", `printf 'echo hi' | sh`, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := pipesDownloadIntoShell(c.line); got != c.want {
				t.Errorf("%q: got %v, want %v", c.line, got, c.want)
			}
		})
	}
}

// TestJoined pins that a command continued with `\` is judged as one
// line, under its first line's number.
func TestJoined(t *testing.T) {
	got := joined([]string{`a \`, "b", "c"})
	if len(got) != 3 {
		t.Fatalf("lines: got %d, want 3 (one per source line)", len(got))
	}
	if got[0] != "a  b" {
		t.Errorf("continued line: got %q, want %q", got[0], "a  b")
	}
	if got[1] != "" {
		t.Errorf("the line it continued into: got %q, want it empty", got[1])
	}
	if got[2] != "c" {
		t.Errorf("next line: got %q, want %q", got[2], "c")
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
		for n, line := range joined(lines(t, path)) {
			if pipesDownloadIntoShell(line) {
				t.Errorf("%s:%d pipes a download into a shell: pin its version and check its hash instead\n%s", path, n+1, line)
			}
		}
	}
}

// joined joins each line continued with a trailing `\` to the lines it
// continues into, so a pipe on a continuation line is judged with the
// download it follows. The result keeps one entry per source line (a
// joined line under its first line's number, the lines it took empty), so
// a finding names the line the command starts on.
func joined(src []string) []string {
	out := make([]string, len(src))
	for i := 0; i < len(src); i++ {
		start, line := i, src[i]
		for strings.HasSuffix(line, `\`) && i+1 < len(src) {
			i++
			line = strings.TrimSuffix(line, `\`) + " " + src[i]
		}
		out[start] = line
	}
	return out
}

func lines(t *testing.T, path string) []string {
	t.Helper()
	b, err := os.ReadFile(path) //nolint:gosec // G304: a file of this repository's own tree, walked above
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return strings.Split(string(b), "\n")
}
