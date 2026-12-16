package controlplane_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// tenantBodies are one TenantCreate twice: as tenantBody writes it, the
// configuration in its fields' order, and with every object's members in
// another order (the configuration's sorted, as an encoder of a map writes
// them) and other whitespace.
func tenantBodies(t *testing.T, name string) (body, reordered string) {
	t.Helper()
	doc, err := json.Marshal(fixture.Document(t))
	if err != nil {
		t.Fatal(err)
	}
	// Decoded with its numbers as sent (no float64 round trip), so the
	// reordered body differs from the first in its members' order alone.
	var m map[string]any
	dec := json.NewDecoder(bytes.NewReader(doc))
	dec.UseNumber()
	if err := dec.Decode(&m); err != nil {
		t.Fatal(err)
	}
	sorted, err := json.Marshal(m) // encoding/json writes a map's members sorted
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(sorted, doc) {
		t.Fatal("the configuration's members are already sorted: the reordered body would not reorder it")
	}
	body = `{"name": "` + name + `", "region": "eu-west", "group_currency": "EUR", "administrator": {"subject": "idp|ada", "display_name": "Ada", "email": "ada@example.com"}, "configuration": ` + string(doc) + `}`
	reordered = "{\n  \"configuration\": " + string(sorted) + ",\n  \"administrator\": {\"email\": \"ada@example.com\", \"display_name\": \"Ada\", \"subject\": \"idp|ada\"},\n" +
		"  \"group_currency\": \"EUR\",\t\"region\": \"eu-west\",\r\n  \"name\": \"" + name + "\"\n}\n"
	return body, reordered
}

// tenantsNamed counts the tenants with the name.
func tenantsNamed(t *testing.T, name string) int {
	t.Helper()
	var n int
	pgtest.Scan(t, `SELECT count(*) FROM tenancy.tenant WHERE name = $1`, []any{name}, &n)
	return n
}

// TestTenantCreationComparedCanonically: the control plane's provisioning
// key compares a JSON body as the unit of work does (ADR-0008, as built):
// a TenantCreate sent again with its members in another order is replayed,
// anything else under the key is refused, and a body not compared in
// canonical form is compared by its bytes.
func TestTenantCreationComparedCanonically(t *testing.T) {
	p := newPlane(t)
	name := "Canon " + uuid.NewString()
	body, reordered := tenantBodies(t, name)
	key := "key-" + uuid.NewString()
	created, _ := p.must(201, "ops|alice", "POST", tenants, body, "Idempotency-Key", key)

	t.Run("reordered is replayed", func(t *testing.T) {
		again, h := p.in(t).must(201, "ops|alice", "POST", tenants, reordered, "Idempotency-Key", key)
		if again["id"] != created["id"] {
			t.Errorf("replayed tenant: got %v, want %v", again["id"], created["id"])
		}
		if got := h.Get("Idempotent-Replayed"); got != "true" {
			t.Errorf("Idempotent-Replayed: got %q, want true", got)
		}
		if n := tenantsNamed(t, name); n != 1 {
			t.Errorf("tenants named %s: got %d, want 1", name, n)
		}
	})
	t.Run("anything else is refused", func(t *testing.T) {
		for _, c := range []struct{ name, body string }{
			{"a changed value", strings.Replace(body, `"display_name": "Ada"`, `"display_name": "Ada B"`, 1)},
			{"an added key", strings.Replace(body, `{"name": `, `{"identity_provider": null, "name": `, 1)},
			{"a changed number", strings.Replace(body, `"first":100000`, `"first":100001`, 1)},
			{"a key named twice", strings.Replace(body, `{"name": `, `{"name": "`+name+`", "name": `, 1)},
		} {
			t.Run(c.name, func(t *testing.T) {
				if c.body == body {
					t.Fatal("the case does not change the body")
				}
				p.in(t).problem(422, "request.idempotency_key_reused", "ops|alice", "POST", tenants, c.body, "Idempotency-Key", key)
			})
		}
		if n := tenantsNamed(t, name); n != 1 {
			t.Errorf("tenants named %s: got %d, want 1", name, n)
		}
	})
	t.Run("compared by bytes", func(t *testing.T) {
		for _, c := range []struct{ name, body, media string }{
			{"a key named twice", strings.Replace(body, `{"name": `, `{"name": "`+name+`", "name": `, 1), "application/json"},
			{"a body not sent as JSON", body, "text/plain"},
		} {
			t.Run(c.name, func(t *testing.T) {
				p := p.in(t)
				key := "key-" + uuid.NewString()
				c.body = strings.ReplaceAll(c.body, name, fresh("Canon")) // a tenant of its own, under a name of its own (000585)
				first, _ := p.must(201, "ops|alice", "POST", tenants, c.body, "Idempotency-Key", key, "Content-Type", c.media)
				again, h := p.must(201, "ops|alice", "POST", tenants, c.body, "Idempotency-Key", key, "Content-Type", c.media)
				if again["id"] != first["id"] {
					t.Errorf("the same bytes' tenant: got %v, want %v", again["id"], first["id"])
				}
				if got := h.Get("Idempotent-Replayed"); got != "true" {
					t.Errorf("the same bytes' Idempotent-Replayed: got %q, want true", got)
				}
				p.problem(422, "request.idempotency_key_reused", "ops|alice", "POST", tenants, " "+c.body, "Idempotency-Key", key, "Content-Type", c.media)
			})
		}
	})
}

// TestTenantKeyRecordedBeforeCanonicalHashing: a provisioning key recorded
// before the control plane compared JSON canonically holds the hash of the
// bytes as sent; the same bytes are replayed, a reordered body refused, as
// they were then. No migration.
func TestTenantKeyRecordedBeforeCanonicalHashing(t *testing.T) {
	p := newPlane(t)
	body, reordered := tenantBodies(t, "Before "+uuid.NewString())
	key := "key-" + uuid.NewString()
	created, _ := p.must(201, "ops|alice", "POST", tenants, body, "Idempotency-Key", key)
	sent := sha256.Sum256([]byte("POST\n" + tenants + "\n" + body))
	pgtest.Exec(t, `UPDATE platform.idempotency_key SET request_hash = $2 WHERE key = $1`, "control|"+key, sent[:])

	again, h := p.must(201, "ops|alice", "POST", tenants, body, "Idempotency-Key", key)
	if again["id"] != created["id"] {
		t.Errorf("the same bytes' tenant: got %v, want %v", again["id"], created["id"])
	}
	if got := h.Get("Idempotent-Replayed"); got != "true" {
		t.Errorf("the same bytes' Idempotent-Replayed: got %q, want true", got)
	}
	p.problem(422, "request.idempotency_key_reused", "ops|alice", "POST", tenants, reordered, "Idempotency-Key", key)
}
