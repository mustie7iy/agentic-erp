package pgtest

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// CopyRows inserts n copies of the row of table whose id is id, in one
// statement, and analyzes the table. A copy takes the row's columns but
// those set names, which take the SQL expression given over r, the row,
// and g, the copy's number from 1 to n; a generated column computes
// itself and id is a new random one unless set names it. Plan tests grow
// a table this way to the size and the mix of tenants whose statistics
// they are about, without entering each row; set gives the columns a
// unique key holds new values. The copies have none of the row's
// children, which a listing's page does not read. They are written with
// the database's triggers off, as Unguarded writes: each is a row the
// rules let in, but a rule on insert may refuse one whose state the row
// has since moved past (a billing document of an order since billed).
func CopyRows(tb testing.TB, table pgx.Identifier, id any, n int, set map[string]string) {
	tb.Helper()
	ctx := context.Background()
	c := Admin(tb)
	name := table.Sanitize()
	rows, _ := c.Query(ctx, `SELECT attname FROM pg_attribute WHERE attrelid = $1::regclass AND attnum > 0 AND NOT attisdropped
		AND attgenerated = '' ORDER BY attnum`, name)
	cols, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		tb.Fatalf("pgtest: columns of %s: %v", name, err)
	}
	exprs := map[string]string{"id": "gen_random_uuid()"}
	for col, expr := range set {
		exprs[col] = expr
	}
	values := make([]string, len(cols))
	for i, col := range cols {
		values[i] = "r." + pgx.Identifier{col}.Sanitize()
		if expr, ok := exprs[col]; ok {
			values[i] = expr
			delete(exprs, col)
		}
	}
	for col := range exprs {
		tb.Fatalf("pgtest: %s has no column %s to set", name, col)
	}
	quoted := make([]string, len(cols))
	for i, col := range cols {
		quoted[i] = pgx.Identifier{col}.Sanitize()
	}
	if err := pgx.BeginFunc(ctx, c, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SET LOCAL session_replication_role = replica`); err != nil {
			return fmt.Errorf("turn triggers off: %w", err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO `+name+` (`+strings.Join(quoted, ", ")+`) SELECT `+strings.Join(values, ", ")+
			` FROM `+name+` r, generate_series(1, $2::int) g WHERE r.id = $1 ORDER BY g`, id, n); err != nil {
			return fmt.Errorf("insert: %w", err)
		}
		return nil
	}); err != nil {
		tb.Fatalf("pgtest: copy the row %v of %s: %v", id, name, err)
	}
	if _, err := c.Exec(ctx, `ANALYZE `+name); err != nil {
		tb.Fatalf("pgtest: analyze %s: %v", name, err)
	}
}

// ReadsAPage checks that list, which answers a page of a listing in the
// transaction tx and returns the number of items on it, reads the page's
// rows of schema's tables whose name is LIKE table, not every row its
// filters select, and fills the page of size. A page reads the one row
// more that tells whether another page follows, and one more again when
// its index orders the sort column without id (an incremental sort reads
// the next row to close the last group). The list runs six times before
// it is measured, as the listings' plan tests always have: a cached
// statement took a generic plan after five runs (pagination.PlanPerCall).
func ReadsAPage(tb testing.TB, ctx context.Context, tx interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}, schema, table string, size int, list func() (int, error)) error {
	tb.Helper()
	for range 6 {
		if _, err := list(); err != nil {
			return err
		}
	}
	before := RowsRead(tb, ctx, tx, schema, table)
	n, err := list()
	if err != nil {
		return err
	}
	got := RowsRead(tb, ctx, tx, schema, table) - before
	if got > size+2 {
		tb.Errorf("rows of %s.%s read for a page of %d: got %d, want at most %d", schema, table, size, got, size+2)
	}
	// Fewer than the page means table names nothing the list reads (a
	// partitioned table's parent, a pattern that matches no table), so
	// nothing was measured.
	if got < size {
		tb.Errorf("rows of %s.%s read for a page of %d: got %d, want at least %d (the statistics count the page)", schema, table, size, got, size)
	}
	if n != size {
		tb.Errorf("items on the page: got %d, want %d", n, size)
	}
	return nil
}
