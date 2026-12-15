package uow_test

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// TestJSONBodyComparedCanonically (review:batch123): a request sent again
// under its Idempotency-Key with a JSON body that differs only in its
// members' order and its whitespace, as a client encoding a map sends it,
// is replayed; any other difference is still refused as a reused key, and
// a body that is not sent as JSON, is not JSON or names a key twice is
// compared byte for byte, as before.
func TestJSONBodyComparedCanonically(t *testing.T) {
	a := newApp(t, pgtest.Pool(t))
	ten := pgtest.NewTenant(t)
	const (
		js    = "application/json"
		patch = "application/merge-patch+json"
		text  = "text/plain"
		doc   = `{"a":1,"b":{"c":[1,2],"d":"x"}}`
	)
	for i, c := range []struct {
		name, first, again     string
		firstMedia, againMedia string
		replayed               bool
	}{
		{"another order and spacing", doc, ` { "b" : {"d":"x", "c":[1, 2]}, "a":1 } `, js, js, true},
		{"a +json media type", doc, `{"b":{"d":"x","c":[1,2]},"a":1}`, patch, patch, true},
		{"the same bytes", doc, doc, js, js, true},
		{"a changed value", doc, `{"b":{"c":[1,2],"d":"y"},"a":1}`, js, js, false},
		{"an added key", doc, `{"b":{"c":[1,2],"d":"x"},"a":1,"e":0}`, js, js, false},
		{"a dropped key", doc, `{"b":{"c":[1,2]},"a":1}`, js, js, false},
		{"a large integer changed", `{"n":12345678901234567890,"m":0}`, `{"m":0,"n":12345678901234567891}`, js, js, false},
		{"a number spelled otherwise", `{"n":1,"m":0}`, `{"m":0,"n":1.0}`, js, js, false},
		{"a string escaped otherwise", `{"s":"x","m":0}`, `{"m":0,"s":"\u0078"}`, js, js, false},
		{"an array reordered", doc, `{"b":{"c":[2,1],"d":"x"},"a":1}`, js, js, false},
		{"a key named twice, the same bytes", `{"a":1,"a":2}`, `{"a":1,"a":2}`, js, js, true},
		{"a key named twice, reordered", `{"a":1,"a":2}`, `{"a":2,"a":1}`, js, js, false},
		{"a key named twice, spaced", `{"a":1,"a":2}`, `{"a":1, "a":2}`, js, js, false},
		{"a key named twice by case, reordered", `{"amount":1,"Amount":2}`, `{"Amount":2,"amount":1}`, js, js, false},
		{"not UTF-8, reordered", "{\"\xff\":1,\"\uFFFD\":2}", "{\"\uFFFD\":2,\"\xff\":1}", js, js, false},
		{"not JSON, the same bytes", `{"a":`, `{"a":`, js, js, true},
		{"not sent as JSON, reordered", `{"a":1,"b":2}`, `{"b":2,"a":1}`, text, text, false},
		{"not sent as JSON, the same bytes", `{"a":1,"b":2}`, `{"a":1,"b":2}`, text, text, true},
		{"no media type, reordered", `{"a":1,"b":2}`, `{"b":2,"a":1}`, "", "", false},
		{"sent as text, then as JSON reordered", `{"a":1,"b":2}`, `{"b":2,"a":1}`, text, js, false},
		{"sent as JSON, then its canonical bytes as text", `{"b":2,"a":1}`, `{"a":1,"b":2}`, js, text, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			a := a.in(t)
			key := fmt.Sprintf("key-canon-%02d", i)
			first := call{method: "POST", path: "/create", key: key, body: c.first, media: c.firstMedia, tenant: ten.ID, subject: ten.Human.Subject}
			if r := a.do(first); r.Code != 201 {
				t.Fatalf("first: got %d, want 201 (%s)", r.Code, r.Body)
			}
			again := first
			again.body, again.media = c.again, c.againMedia
			r := a.do(again)
			switch {
			case c.replayed && (r.Code != 201 || r.Header().Get("Idempotent-Replayed") != "true"):
				t.Errorf("sent again: got %d %q, want the first answer replayed (%s)", r.Code, r.Header().Get("Idempotent-Replayed"), r.Body)
			case !c.replayed && (r.Code != 422 || !bytes.Contains(r.Body.Bytes(), []byte("request.idempotency_key_reused"))):
				t.Errorf("sent again: got %d, want 422 request.idempotency_key_reused (%s)", r.Code, r.Body)
			}
		})
	}
	if got, want := operations(t, ten), 21; got != want {
		t.Errorf("operations: got %d, want %d (one a key)", got, want)
	}
}

// TestKeyRecordedBeforeCanonicalHashing: a key whose stored hash is of the
// bytes as sent, as every key was before JSON bodies were compared
// canonically, still replays those bytes and refuses anything else,
// another member order included, as it did; a new key keeps the hash of
// the canonical form, under a tag no bytes' hash can have.
func TestKeyRecordedBeforeCanonicalHashing(t *testing.T) {
	a := newApp(t, pgtest.Pool(t))
	ten := pgtest.NewTenant(t)
	sent := `{"b":2, "a":1}`
	c := call{method: "POST", path: "/create", key: "key-before-01", body: sent, media: "application/json", tenant: ten.ID, subject: ten.Human.Subject}
	if r := a.do(c); r.Code != 201 {
		t.Fatalf("first: got %d, want 201 (%s)", r.Code, r.Body)
	}
	canonical := sha256.Sum256([]byte("\x00json\nPOST\n/create\n" + `{"a":1,"b":2}`))
	if n := count(t, `SELECT count(*) FROM platform.idempotency_key WHERE tenant_id = $1 AND key = $2 AND request_hash = $3`,
		ten.ID, c.key, canonical[:]); n != 1 {
		t.Fatalf("stored hash: got %d keys with the canonical form's hash, want 1", n)
	}
	raw := sha256.Sum256([]byte("POST\n/create\n" + sent))
	pgtest.Exec(t, `UPDATE platform.idempotency_key SET request_hash = $3 WHERE tenant_id = $1 AND key = $2`, ten.ID, c.key, raw[:])
	if r := a.do(c); r.Code != 201 || r.Header().Get("Idempotent-Replayed") != "true" {
		t.Errorf("the same bytes: got %d %q, want the first answer replayed", r.Code, r.Header().Get("Idempotent-Replayed"))
	}
	reordered := c
	reordered.body = `{"a":1,"b":2}`
	if r := a.do(reordered); r.Code != 422 {
		t.Errorf("another order: got %d, want 422 as before (%s)", r.Code, r.Body)
	}
}
