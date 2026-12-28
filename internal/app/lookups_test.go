package app

import (
	"log/slog"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/lookups"
)

// TestLookupKindsRefused (ADR-0087 §3): a kind the registry refuses, a
// party kind registered without its flag, stops the API's construction.
// (TestLookupKinds, beside the package, holds the kinds served against
// the contract's.)
func TestLookupKindsRefused(t *testing.T) {
	if _, err := lookupEndpoints(Config{}); err != nil {
		t.Fatalf("the kinds as wired: got %v, want them registered", err)
	}
	lookupKinds = func() map[string]lookups.Kind {
		return map[string]lookups.Kind{"customer": {Provider: LookupKinds()["permission"].Provider}}
	}
	t.Cleanup(func() { lookupKinds = LookupKinds })
	if _, err := New(Config{Log: slog.New(slog.DiscardHandler)}); err == nil || !strings.Contains(err.Error(), "kind customer: party flag false") {
		t.Errorf("a party kind registered without its flag: got %v, want the API not built", err)
	}
}
