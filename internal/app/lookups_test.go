package app

import (
	"encoding/json"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/api"
	"github.com/mustie7iy/agentic-erp/internal/lookups"
)

// TestLookupKinds (ADR-0087 §4): the kinds the API serves and the party
// kinds are the pick lists the contract names, no more and no fewer, so a
// kind cannot be served unannounced or announced unserved; and a kind the
// registry refuses stops the API's construction.
func TestLookupKinds(t *testing.T) {
	ep, err := lookupEndpoints(Config{})
	if err != nil {
		t.Fatal(err)
	}
	served := ep.Kinds.Served()
	if !slices.Contains(served, "tax_code") || !slices.Contains(served, "permission") || !slices.Contains(served, "credit_note_reason") {
		t.Errorf("served: got %v, want the configuration's lists, the permission catalog and the credit note reasons", served)
	}
	named := contractKinds(t)
	for _, kind := range served {
		if !slices.Contains(named, kind) {
			t.Errorf("kind %s: served but not named by the contract's listLookupEntries", kind)
		}
	}
	for _, kind := range named {
		// A party kind may wait for its provider; any other is served.
		if !slices.Contains(served, kind) && !slices.Contains(lookups.PartyKinds(), kind) {
			t.Errorf("kind %s: named by the contract but neither served nor a party kind", kind)
		}
	}
	for _, kind := range lookups.PartyKinds() {
		if !slices.Contains(named, kind) {
			t.Errorf("party kind %s: not named by the contract's listLookupEntries", kind)
		}
	}
	lookupKinds = func() map[string]lookups.Kind {
		return map[string]lookups.Kind{"customer": {Provider: LookupKinds()["permission"].Provider}}
	}
	t.Cleanup(func() { lookupKinds = LookupKinds })
	if _, err := New(Config{Log: slog.New(slog.DiscardHandler)}); err == nil || !strings.Contains(err.Error(), "kind customer: party flag false") {
		t.Errorf("a party kind registered without its flag: got %v, want the API not built", err)
	}
}

// contractKinds are the pick lists the contract's listLookupEntries names
// (the open enumeration of its kind).
func contractKinds(t *testing.T) []string {
	t.Helper()
	var spec struct {
		Paths map[string]struct {
			Get struct {
				Parameters []struct {
					Name   string `json:"name"`
					Schema struct {
						Kinds []string `json:"x-extensible-enum"`
					} `json:"schema"`
				} `json:"parameters"`
			} `json:"get"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(api.SpecJSON(), &spec); err != nil {
		t.Fatal(err)
	}
	for _, p := range spec.Paths["/v1/lookups/{kind}"].Get.Parameters {
		if p.Name == "kind" && len(p.Schema.Kinds) > 0 {
			return p.Schema.Kinds
		}
	}
	t.Fatal("the contract's listLookupEntries names no kinds")
	return nil
}
