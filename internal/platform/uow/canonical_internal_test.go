package uow

import (
	"bytes"
	"encoding/json"
	"reflect"
	"runtime"
	"strings"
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
		"a key named twice, by case":  {`{"amount":1,"b":{"Amount":2,"amount":3}}`, "", false},
		"a key named twice, folded":   {"{\"k\":1,\"\u212a\":2}", "", false},
		"not UTF-8":                   {"{\"\xff\":1,\"\uFFFD\":2}", "", false},
		"brackets in a string":        {`{"a":"[{\"[","b":[[1]]}`, `{"a":"[{\"[","b":[[1]]}`, true},
		"nested to the limit":         {strings.Repeat("[", maxDepth) + strings.Repeat("]", maxDepth), strings.Repeat("[", maxDepth) + strings.Repeat("]", maxDepth), true},
		"nested past the limit":       {strings.Repeat(`{"a":`, maxDepth+1) + "1" + strings.Repeat("}", maxDepth+1), "", false},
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

// TestCanonicalCost: the largest body the unit of work reads, nested as
// deep as canonical form goes, costs a bounded number of copies of
// itself; nested deeper, it is refused before any copy.
func TestCanonicalCost(t *testing.T) {
	inner := strings.Repeat("x", 5<<20)
	for _, c := range []struct {
		name   string
		levels int
		ok     bool
	}{{"at the limit", maxDepth, true}, {"past the limit", 9000, false}} {
		t.Run(c.name, func(t *testing.T) {
			body := []byte(strings.Repeat(`{"a":`, c.levels) + `"` + inner + `"` + strings.Repeat("}", c.levels))
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			_, ok := canonicalJSON(body)
			runtime.ReadMemStats(&after)
			if ok != c.ok {
				t.Fatalf("canonical: got ok %v, want %v", ok, c.ok)
			}
			if got, most := after.TotalAlloc-before.TotalAlloc, uint64(2*maxDepth*len(body)); got > most {
				t.Errorf("allocated: got %d bytes, want at most %d", got, most)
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
