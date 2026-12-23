package sales

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// PriceMigration is sales prices as the integration context's migration
// runs take them over from SAP's condition records and read them back for
// their reconciliation (V277; ADR-0067 As built V277). It records through
// V276's batches: each record checked as createSalesPrice checks one
// (checkPrice), audited and published as SalesPriceChanged, in batches of
// origin sap.
//
// Batch bounds the records of one batch, 0 for the bound of every batch
// (maxBatchRecords, which the database holds a batch to; a smaller one
// is for tests): a company's records beyond it go into further batches.
type PriceMigration struct {
	Endpoints *Endpoints
	Batch     int
}

// TakeOver records a company's records taken over from SAP, in the order
// given, in one batch, or several of at most Batch records each,
// all for the reason given. Every record is checked first, a wrong one's
// fields named <ref>.<field> by its ref (refs[i] names ins[i]), and one
// wrong record records nothing (422 sales.price_takeover_invalid). It
// answers the batches recorded with their records' ids, in order.
func (m PriceMigration) TakeOver(ctx context.Context, legalEntity uuid.UUID, reason string, ins []PriceInput, refs []string) ([]PriceBatch, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	e := m.Endpoints
	le, err := e.company(ctx, legalEntity)
	if err != nil {
		return nil, err
	}
	records, bad, err := e.checkAll(ctx, tx, le, ins, func(i int, f string) string { return refs[i] + "." + f })
	if err != nil {
		return nil, err
	}
	if len(bad) > 0 {
		return nil, batchInvalid("sales.price_takeover_invalid", "Some records taken over from SAP are not valid price records; nothing was recorded.", bad)
	}
	size := m.Batch
	if size <= 0 || size > maxBatchRecords {
		size = maxBatchRecords
	}
	var out []PriceBatch
	for start := 0; start < len(records); start += size {
		part := records[start:min(start+size, len(records))]
		b, err := recordBatch(ctx, BatchSAP, reason, planned{tx: tx, p: p, le: le, records: part})
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, nil
}

// Prices are the records with the ids, by id, whatever their company;
// an id of none is absent.
func (PriceMigration) Prices(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]Price, error) {
	return byIDs(ctx, priceSelect+` WHERE p.id = ANY($1) ORDER BY p.id`, ids, scanPrice, func(p Price) uuid.UUID { return p.ID }, "prices")
}

// byIDs reads what the query selects for the ids ($1), whatever its
// company, by id, for a migration run's reconciliation (V277, V258):
// what is listed as what in the error.
func byIDs[T any](ctx context.Context, query string, ids []uuid.UUID, scan func(pgx.Row) (T, error), id func(T) uuid.UUID,
	what string) (map[uuid.UUID]T, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	rows, _ := tx.Query(ctx, query, ids)
	read, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (T, error) { return scan(r) })
	if err != nil {
		return nil, fmt.Errorf("sales: read %d %s taken over: %w", len(ids), what, err)
	}
	out := make(map[uuid.UUID]T, len(read))
	for _, v := range read {
		out[id(v)] = v
	}
	return out, nil
}
