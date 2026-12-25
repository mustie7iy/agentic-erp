package inventory_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// TestListReadsOnlyItsPageInASharedTable: a page of the tenant's material
// documents reads the documents on it in a table another tenant's 49,000
// documents share with its 1,000 (ADR-0045 As built, keyset). The list
// has no company condition, so the planner estimates the page's rows from
// the tenant's frequency alone, which it knows (about 960), and both
// directions walk the page index (material_document_by_created_at).
func TestListReadsOnlyItsPageInASharedTable(t *testing.T) {
	e, o := setup(t), setup(t)
	mine, other := e.post(t, "561", e.item("1", "EA", nil)), o.post(t, "561", o.item("1", "EA", nil))
	table, seed := pgx.Identifier{"inventory", "material_document"}, map[string]string{"number": `'SEED' || lpad(g::text, 6, '0')`}
	pgtest.CopyRows(t, table, other["id"], 48999, seed)
	pgtest.CopyRows(t, table, mine["id"], 999, seed)
	h := endpoints(t)
	const size = 50
	for _, order := range []string{"created_at desc", "created_at"} {
		t.Run(order, func(t *testing.T) {
			if err := e.inRequest(t, func(ctx context.Context) error {
				tx, _ := reqctx.TxFrom(ctx) // InRequest always puts its transaction in the context
				return pgtest.ReadsAPage(t, ctx, tx, "inventory", `material\_document`, size, func() (int, error) {
					res, err := h.ListMaterialDocuments(ctx, gen.ListMaterialDocumentsParams{PageSize: gen.NewOptInt32(size), OrderBy: gen.NewOptString(order)})
					if err != nil {
						return 0, err
					}
					return len(res.(*gen.MaterialDocumentPage).Items), nil
				})
			}); err != nil {
				t.Fatalf("list: %v", err)
			}
		})
	}
}
