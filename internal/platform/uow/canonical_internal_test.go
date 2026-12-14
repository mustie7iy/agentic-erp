package uow

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
)

// TestCanonicalJSON: a JSON body loses its insignificant whitespace and
// its objects' members are put in the order of their keys' bytes, at
// every depth; strings, numbers and arrays keep what was sent; a body
// that is not JSON, or names a key twice, has no canonical form.
func TestCanonicalJSON(t *testing.T) {
	for name, c := range map[string]struct {
		in, want string
		ok       bool
	}{
		"keys sorted at every depth":  {` { "b" : {"d":"x" , "c":[ 1, 2 ]}, "a":1 } `, `{"a":1,"b":{"c":[1,2],"d":"x"}}`, true},
		"empty object and array":      {"{\"a\":{},\t\"b\":[ ]\r\n}", `{"a":{},"b":[]}`, true},
		"arrays keep their order":     {`[3, {"z":null,"y":true}, false]`, `[3,{"y":true,"z":null},false]`, true},
		"numbers keep their bytes":    {`{"n":1.0,"m":12345678901234567890,"e":1E+2}`, `{"e":1E+2,"m":12345678901234567890,"n":1.0}`, true},
		"strings keep their escapes":  {`{"s":"\u0078","q":"a\"b\\"}`, `{"q":"a\"b\\","s":"\u0078"}`, true},
		"escaped keys by their bytes": {`{"\u0062":1,"a":2}`, `{"\u0062":1,"a":2}`, true},
		"a scalar body":               {` "x" `, `"x"`, true},
		"a key named twice":           {`{"a":1,"a":2}`, "", false},
		"a key named twice, escaped":  {`{"a":1,"b":{"\u0061":2,"a":3}}`, "", false},
		"not JSON":                    {`{"a":`, "", false},
		"empty":                       {``, "", false},
	} {
		t.Run(name, func(t *testing.T) {
			got, ok := canonicalJSON([]byte(c.in))
			if ok != c.ok {
				t.Fatalf("canonical: got ok %v, want %v", ok, c.ok)
			}
			if ok && string(got) != c.want {
				t.Errorf("canonical: got %s, want %s", got, c.want)
			}
		})
	}
}

// TestCanonicalOf: only a body sent as JSON has a canonical form.
func TestCanonicalOf(t *testing.T) {
	for _, c := range []struct {
		media string
		ok    bool
	}{
		{"application/json", true},
		{"application/merge-patch+json; charset=utf-8", true},
		{"text/plain", false},
		{"", false},
		{"application/json; =", false},
	} {
		t.Run(c.media, func(t *testing.T) {
			if _, ok := canonicalOf(c.media, []byte(`{"a":1}`)); ok != c.ok {
				t.Errorf("canonical of %q: got %v, want %v", c.media, ok, c.ok)
			}
		})
	}
}

// FuzzCanonicalJSON: whatever the body, its canonical form, when it has
// one, is JSON of the same value (numbers compared by their text), and
// canonical already.
func FuzzCanonicalJSON(f *testing.F) {
	for _, s := range []string{`{"b":[1,{"d":2,"c":"\""}],"a":null}`, `[]`, `{"a":1,"a":2}`, `{"\u0061":1}`, ` 1.5e3 `, `{`} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, body []byte) {
		out, ok := canonicalJSON(body)
		if !ok {
			return
		}
		if again, _ := canonicalJSON(out); !bytes.Equal(again, out) {
			t.Fatalf("canonical twice: got %s, want %s", again, out)
		}
		if got, want := decoded(t, out), decoded(t, body); !reflect.DeepEqual(got, want) {
			t.Fatalf("canonical value: got %v, want %v", got, want)
		}
	})
}

// decoded is body's value, numbers as their text.
func decoded(t *testing.T, body []byte) any {
	t.Helper()
	d := json.NewDecoder(bytes.NewReader(body))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		t.Fatalf("decode %q: %v", body, err)
	}
	return v
}
