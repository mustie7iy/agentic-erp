// Command specjson writes the API contract as JSON beside the code
// generated from it (make generate: api/gen/openapi.json from
// api/openapi.yaml), which api.SpecJSON embeds: the command line decodes
// the JSON about five times faster than the YAML, once per `erp call`
// (walkrace, 06 §6.5). It imports nothing of the api package, which
// cannot build while ogen's --clean has removed the file it embeds.
//
// Usage: specjson <contract.yaml> <out.json>. It exits 0 when it wrote
// the file, 2 when it could not.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"

	"gopkg.in/yaml.v3"
)

var exit = os.Exit

func main() { exit(run(os.Args[1:], os.Stderr)) }

func run(args []string, stderr io.Writer) int {
	if len(args) != 2 {
		_, _ = fmt.Fprintln(stderr, "usage: specjson <contract.yaml> <out.json>") // best effort: the exit code reports it
		return 2
	}
	src, err := os.ReadFile(args[0]) // #nosec G304 G703 -- make generate names the contract on the command line
	if err == nil {
		var out []byte
		if out, err = contractJSON(src); err == nil {
			err = os.WriteFile(args[1], out, 0o644) // #nosec G306 G703 -- a generated source file, committed and read by everyone
		}
	}
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "specjson:", err) // best effort: the exit code reports it
		return 2
	}
	return 0
}

// contractJSON is a YAML contract as one line of JSON, its object keys in
// sorted order (encoding/json's), so the same contract gives the same
// bytes.
func contractJSON(src []byte) ([]byte, error) {
	var doc any
	if err := yaml.Unmarshal(src, &doc); err != nil {
		return nil, fmt.Errorf("contract: %w", err)
	}
	b, err := json.Marshal(doc)
	if err != nil {
		return nil, fmt.Errorf("contract as JSON: %w", err)
	}
	return append(b, '\n'), nil
}
