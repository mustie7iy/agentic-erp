package inventory

import (
	"context"

	"github.com/mustie7iy/agentic-erp/internal/platform/lookup"
)

// The pick lists of batch and serial numbers (ADR-0087). A number is
// unique in its material only and a query names no material, so each
// list is of the distinct numbers: an entry has no id and no name, and a
// form sends the number beside its material as it does today. Numbers are
// kept in capitals; the prefix is compared in capitals on the column,
// which the indexes of 000691 and 000692 serve, in the order of those
// indexes (by character code). Their queries name the cursor, the order
// and the limit themselves, as lookup.Rows does around them: a grouped
// query is not merged into the one around it, and without its own limit
// the planner at times read and sorted every number for a page (seen in
// the race run of step 8).

// LookupBatches is the tenant's batch numbers.
func LookupBatches(ctx context.Context, q lookup.Query) ([]lookup.Entry, error) {
	return lookup.Rows(ctx, q, lookup.Select{Kind: "batches",
		SQL: `SELECT '', number COLLATE "C", '', false FROM inventory.batch WHERE number ^@ upper($5) AND number COLLATE "C" > $6
			GROUP BY number COLLATE "C" ORDER BY number COLLATE "C" LIMIT $7`})
}

// LookupSerialNumbers is the serial numbers whose last movement was in a
// company the caller may act in, as GET /v1/serial-numbers has them; in
// the company asked for when the query names one.
func LookupSerialNumbers(ctx context.Context, q lookup.Query) ([]lookup.Entry, error) {
	return lookup.Rows(ctx, q, lookup.Select{Kind: "serial numbers", Company: lookup.CompanyOptional,
		SQL: `SELECT '', number COLLATE "C", '', false FROM inventory.serial
			WHERE ($1 OR legal_entity_id = ANY($2)) AND ($3::uuid IS NULL OR legal_entity_id = $3) AND number ^@ upper($5) AND number COLLATE "C" > $6
			GROUP BY number COLLATE "C" ORDER BY number COLLATE "C" LIMIT $7`})
}
