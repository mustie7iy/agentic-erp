package api

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"

	"gopkg.in/yaml.v3"
)

// TestSpecJSON: the embedded JSON contract (gen/openapi.json, which make
// generate writes with cmd/specjson) is openapi.yaml's document, so that
// the command line, which reads the JSON (apitools), offers what the
// contract says. Decoded as apitools decodes it, it equals the YAML
// decoded, every integer the same number: JSON's float64 holds an
// integer exactly only up to 2^53, so a larger one in the contract fails
// here rather than change on its way.
func TestSpecJSON(t *testing.T) {
	var fromYAML, fromJSON any
	if err := yaml.Unmarshal(openapiYAML, &fromYAML); err != nil {
		t.Fatalf("openapi.yaml: %v", err)
	}
	if err := json.Unmarshal(SpecJSON(), &fromJSON); err != nil {
		t.Fatalf("gen/openapi.json: %v", err)
	}
	want, err := asJSONNumbers(fromYAML, "#")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(fromJSON, want) {
		t.Errorf("gen/openapi.json: got a document other than openapi.yaml's, want the same: run make generate")
	}
}

// TestSpecJSONRefusesInexactIntegers: asJSONNumbers, which TestSpecJSON
// compares with, refuses an integer JSON's float64 would round and a
// value JSON has no form for.
func TestSpecJSONRefusesInexactIntegers(t *testing.T) {
	for name, v := range map[string]any{
		"an integer above 2^53": map[string]any{"maximum": 1<<53 + 1},
		"a nested one":          []any{map[string]any{"x": -(1<<53 + 1)}},
		"a timestamp":           map[string]any{"example": struct{}{}},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := asJSONNumbers(v, "#"); err == nil {
				t.Errorf("asJSONNumbers(%v): got no error, want one", v)
			}
		})
	}
	got, err := asJSONNumbers(map[string]any{"a": []any{1, 2.5, "x", true, nil}}, "#")
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]any{"a": []any{1.0, 2.5, "x", true, nil}}; !reflect.DeepEqual(got, want) {
		t.Errorf("asJSONNumbers: got %v, want %v", got, want)
	}
}

// asJSONNumbers is v, decoded from YAML, as encoding/json decodes the same
// document: every integer a float64, exactly.
func asJSONNumbers(v any, at string) (any, error) {
	switch n := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(n))
		for k, x := range n {
			c, err := asJSONNumbers(x, at+"/"+k)
			if err != nil {
				return nil, err
			}
			out[k] = c
		}
		return out, nil
	case []any:
		out := make([]any, len(n))
		for i, x := range n {
			c, err := asJSONNumbers(x, fmt.Sprintf("%s/%d", at, i))
			if err != nil {
				return nil, err
			}
			out[i] = c
		}
		return out, nil
	case int:
		if f := float64(n); int(f) != n || n > 1<<53 || n < -(1<<53) {
			return nil, fmt.Errorf("%s: the integer %d is beyond what JSON's float64 holds exactly", at, n)
		}
		return float64(n), nil
	case float64, string, bool, nil:
		return v, nil
	}
	return nil, fmt.Errorf("%s: a %T, which JSON has no form for", at, v)
}
