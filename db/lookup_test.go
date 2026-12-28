package db

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// TestLookupPermissions (migration 000691; ADR-0087 §3): the two
// permissions of the lookup operation are seeded and are no approval
// permissions, so an agent's role may hold them.
func TestLookupPermissions(t *testing.T) {
	need(t)
	rows, err := testDB.Query(context.Background(), `SELECT code FROM ref.permission WHERE code LIKE 'lookup.%' AND NOT is_approval ORDER BY code`)
	if err != nil {
		t.Fatal(err)
	}
	codes, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	if got, want := strings.Join(codes, " "), "lookup.code.read lookup.party.read"; got != want {
		t.Errorf("the lookup permissions: got %q, want %q", got, want)
	}
}
