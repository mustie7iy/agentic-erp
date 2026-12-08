package inventory

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// Revaluation is a change in a valuation's value that no goods movement
// made (ADR-0082 §8; ADR-0044 As built V549), of kind price_change or
// invoice_difference: a price change that revalued stock or the stock's part of
// a supplier invoice's price difference, dated by the day its journal
// entry was posted on: with the material documents' lines it makes up the
// valuation's value as at a day (analytics' stock as at a day, V549).
type Revaluation struct {
	ID, ValuationID, LegalEntityID, MaterialID, PlantID uuid.UUID
	Kind                                                string
	PostingDate                                         time.Time
	Amount                                              money.Minor
	Currency                                            string
	Exponent                                            int
	SupplierInvoiceID                                   *uuid.UUID
	EntryID                                             uuid.UUID
	EntryYear                                           int16
	EntryNumber                                         string
	CreatedAt                                           time.Time
	CreatedBy                                           uuid.UUID
}

// revaluationSelect reads both kinds as one list: a price change that
// revalued nothing (no stock, amount 0, no entry) changed no value and is
// not one. The union is a subquery so that the keyset condition and the
// ORDER BY that ks.SQL appends can name its created_at and id.
const revaluationSelect = `SELECT * FROM (
		SELECT p.id, v.id AS valuation_id, v.legal_entity_id, v.material_id, v.plant_id, 'price_change' AS kind, p.posting_date, p.amount, v.currency,
			c.exponent, NULL::uuid AS supplier_invoice_id, p.journal_entry_id, p.journal_entry_year, p.journal_entry_number, p.created_at, p.created_by
		FROM inventory.price_change p JOIN inventory.valuation v ON v.tenant_id = p.tenant_id AND v.id = p.valuation_id
			JOIN ref.currency c ON c.code = v.currency
		WHERE p.journal_entry_id IS NOT NULL
		UNION ALL
		SELECT d.id, v.id, v.legal_entity_id, v.material_id, v.plant_id, 'invoice_difference', d.posting_date, d.amount, v.currency,
			c.exponent, d.supplier_invoice_id, d.journal_entry_id, d.journal_entry_year, d.journal_entry_number, d.created_at, d.created_by
		FROM inventory.invoice_difference d JOIN inventory.valuation v ON v.tenant_id = d.tenant_id AND v.id = d.valuation_id
			JOIN ref.currency c ON c.code = v.currency) r
	WHERE ($1 OR legal_entity_id = ANY($2)) AND ($3::uuid IS NULL OR material_id = $3) AND ($4::uuid IS NULL OR plant_id = $4)`

var revaluationSort = pagination.Sort{Default: "created_at", Fields: []pagination.Field{{Name: "created_at", Column: "created_at", Type: "timestamptz"}}}

// ListMaterialRevaluations implements GET /v1/material-revaluations: the
// revaluations of the valuations in the plants of the companies the caller
// may act in, in the order they were made, filtered by material and plant.
func (e *Endpoints) ListMaterialRevaluations(ctx context.Context, params gen.ListMaterialRevaluationsParams) (gen.ListMaterialRevaluationsRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	material, plant := apitypes.Ptr[uuid.UUID](params.MaterialID), apitypes.Ptr[uuid.UUID](params.PlantID)
	ks, err := e.Pages.Keyset(revaluationSort, fmt.Sprintf("listMaterialRevaluations|%s|%s", material, plant),
		apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, fmt.Errorf("inventory: page of revaluations: %w", err)
	}
	a, err := access(ctx)
	if err != nil {
		return nil, err
	}
	query, args := ks.SQL(revaluationSelect, []any{a.All, a.IDs, material, plant})
	rows, _ := tx.Query(ctx, query, args...)
	rs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Revaluation, error) {
		var v Revaluation
		err := r.Scan(&v.ID, &v.ValuationID, &v.LegalEntityID, &v.MaterialID, &v.PlantID, &v.Kind, &v.PostingDate, &v.Amount, &v.Currency, &v.Exponent,
			&v.SupplierInvoiceID, &v.EntryID, &v.EntryYear, &v.EntryNumber, &v.CreatedAt, &v.CreatedBy)
		return v, errs.Wrapf(err, "scan revaluation")
	})
	if err != nil {
		return nil, fmt.Errorf("inventory: list revaluations: %w", err)
	}
	items, next, err := apitypes.PageWith(ks, rs, func(v Revaluation) (string, uuid.UUID) { return pagination.Instant(v.CreatedAt), v.ID },
		func(page []Revaluation) (refs, error) { return e.revaluationRefs(ctx, page) }, revaluationAPI)
	if err != nil {
		return nil, err
	}
	return &gen.MaterialRevaluationPage{Items: items, NextPageToken: next}, nil
}

// revaluationRefs reads what revaluations name.
func (e *Endpoints) revaluationRefs(ctx context.Context, rs []Revaluation) (refs, error) {
	var ms, units, companies []uuid.UUID
	for _, v := range rs {
		ms, units, companies = append(ms, v.MaterialID), append(units, v.PlantID), append(companies, v.LegalEntityID)
	}
	return e.read(ctx, ms, units, nil, companies)
}

// revaluationAPI is a revaluation as the API gives it, naming its
// material, plant and company.
func revaluationAPI(v Revaluation, r refs) gen.MaterialRevaluation {
	return gen.MaterialRevaluation{ID: v.ID, Kind: v.Kind, ValuationID: v.ValuationID, MaterialID: v.MaterialID, MaterialNumber: r.materials[v.MaterialID].Number,
		PlantID: v.PlantID, PlantCode: r.units[v.PlantID].Code, LegalEntityID: v.LegalEntityID, CompanyCode: r.companies[v.LegalEntityID].Code,
		PostingDate: v.PostingDate, Amount: apitypes.Money(v.Amount, v.Currency, v.Exponent), SupplierInvoiceID: apitypes.OptUUID(v.SupplierInvoiceID),
		JournalEntryID: v.EntryID, JournalEntryYear: int32(v.EntryYear), JournalEntryNumber: v.EntryNumber, CreatedAt: v.CreatedAt, CreatedBy: v.CreatedBy}
}
