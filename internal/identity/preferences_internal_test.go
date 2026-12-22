package identity

import (
	"errors"
	"net/http"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// TestFirstChangesAtOnce: of two first changes of a person's preferences
// at once, both reading version 0, the one whose row is already there
// when it saves is refused as stale (412 request.version_mismatch) and
// writes nothing.
func TestFirstChangesAtOnce(t *testing.T) {
	ten := pgtest.NewTenant(t)
	pgtest.Exec(t, `INSERT INTO identity.workspace_preference (tenant_id, principal_id, sidebar) VALUES ($1, $2, 'stone')`, ten.ID, ten.Human.ID)
	tx, err := pgtest.Admin(t).Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }() // a test's own transaction, rolled back after use
	prefs := Preferences{Pinned: []string{"/journal"}, Sidebar: "graphite"}
	err = savePreferences(t.Context(), tx, reqctx.Principal{ID: ten.Human.ID, TenantID: ten.ID}, &prefs)
	var p *problem.Problem
	if !errors.As(err, &p) || p.Status != http.StatusPreconditionFailed || p.Code != "request.version_mismatch" {
		t.Fatalf("got %v, want 412 request.version_mismatch", err)
	}
	if prefs.Version != 0 {
		t.Errorf("version: got %d, want 0, nothing saved", prefs.Version)
	}
}
