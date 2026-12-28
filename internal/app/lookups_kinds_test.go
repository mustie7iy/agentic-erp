package app_test

import (
	"slices"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/lookups"
)

// TestLookupKinds (ADR-0087 §4): the kinds the API serves are the pick
// lists the contract names, no more and no fewer, so a kind cannot be
// served unannounced or announced unserved; and every party kind is
// among them, flagged (Register refuses one without its flag).
func TestLookupKinds(t *testing.T) {
	kinds := lookups.NewRegistry()
	if err := kinds.RegisterAll(app.LookupKinds()); err != nil {
		t.Fatal(err)
	}
	served := kinds.Served()
	for _, kind := range []string{"tax_code", "permission", "credit_note_reason", "currency", "account", "material", "supplier", "user"} {
		if !slices.Contains(served, kind) {
			t.Errorf("served: got %v, want %s among them: the configuration's lists, the fixed lists, the master data and the party kinds", served, kind)
		}
	}
	if named := apitest.LookupKinds(t); !slices.Equal(served, slices.Sorted(slices.Values(named))) {
		t.Errorf("served: got %v, want exactly the kinds the contract's listLookupEntries names, %v", served, named)
	}
	for _, kind := range lookups.PartyKinds() {
		if !slices.Contains(served, kind) {
			t.Errorf("party kind %s: not served", kind)
		}
	}
}
