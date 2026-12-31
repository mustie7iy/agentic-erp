package app

import (
	"errors"
	"log/slog"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/agents"
)

// TestAskable: the allow-list builds from the agents' declarations and
// the contract, every agent on it reading something, and a list that does
// not build stops the API's construction.
func TestAskable(t *testing.T) {
	c, err := Askable()
	if err != nil {
		t.Fatal(err)
	}
	if got := len(c.Names()); got != 17 {
		t.Errorf("askable agents: got %d, want 17", got)
	}
	for _, name := range c.Names() {
		if len(c[name].Requires()) == 0 {
			t.Errorf("%s: got no permission required, want its reads' permissions", name)
		}
	}
	askableAgents = func() (agents.Catalog, error) { return nil, errors.New("reads unknown") }
	t.Cleanup(func() { askableAgents = Askable })
	if _, err := New(Config{Log: slog.New(slog.DiscardHandler)}); err == nil || err.Error() != "reads unknown" {
		t.Errorf("got %v, want the allow-list's error", err)
	}
}
