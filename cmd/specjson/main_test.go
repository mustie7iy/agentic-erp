package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	dir := t.TempDir()
	write := func(name, src string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	good := write("good.yaml", "openapi: 3.1.0\npaths:\n  /v1/x:\n    get: {operationId: getX, parameters: [{name: page_size, in: query, schema: {type: integer, maximum: 200}}]}\ninfo: {title: \"<a> & b\"}\n")
	bad := write("bad.yaml", "paths: [")
	nan := write("nan.yaml", "x: .nan\n")
	out := filepath.Join(dir, "out.json")
	for _, c := range []struct {
		name, want string
		args       []string
		code       int
	}{
		{name: "written", args: []string{good, out}, code: 0},
		{name: "no arguments", args: nil, code: 2, want: "usage: specjson"},
		{name: "no contract", args: []string{filepath.Join(dir, "none.yaml"), out}, code: 2, want: "no such file"},
		{name: "not YAML", args: []string{bad, out}, code: 2, want: "specjson: contract:"},
		{name: "no JSON form", args: []string{nan, out}, code: 2, want: "specjson: contract as JSON:"},
		{name: "no directory to write to", args: []string{good, filepath.Join(dir, "none", "out.json")}, code: 2, want: "no such file"},
	} {
		t.Run(c.name, func(t *testing.T) {
			var stderr strings.Builder
			if got := run(c.args, &stderr); got != c.code {
				t.Errorf("run(%v): got exit %d, want %d (%s)", c.args, got, c.code, stderr.String())
			}
			if !strings.Contains(stderr.String(), c.want) {
				t.Errorf("run(%v): got standard error %q, want it to contain %q", c.args, stderr.String(), c.want)
			}
		})
	}
	got, err := os.ReadFile(out) // #nosec G304 -- the test's own file
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"info":{"title":"\u003ca\u003e \u0026 b"},"openapi":"3.1.0","paths":{"/v1/x":{"get":{"operationId":"getX","parameters":[{"in":"query","name":"page_size","schema":{"maximum":200,"type":"integer"}}]}}}}` + "\n"
	if string(got) != want {
		t.Errorf("the JSON: got %s, want %s", got, want)
	}
}

func TestMain_exits(t *testing.T) {
	var code int
	exit = func(c int) { code = c }
	t.Cleanup(func() { exit = os.Exit })
	args := os.Args
	t.Cleanup(func() { os.Args = args })
	os.Args = []string{"specjson"}
	main()
	if code != 2 {
		t.Errorf("main without arguments: got exit %d, want 2", code)
	}
}
