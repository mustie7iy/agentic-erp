package inventory

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// documentSelect reads material documents with their movements in line
// order and the documents they reverse and that reverse them; a line
// moves its serial numbers via transit or not, and from or back into the
// transit of one goods issue, all alike (S2g3).
const documentSelect = `SELECT d.id, d.legal_entity_id, d.fiscal_year, d.number, d.movement_type, d.posting_date, d.header_text, d.reversal_of_id,
		o.number AS reversal_of_number, r.id AS reversed_by_id, r.number AS reversed_by_number, d.created_at, d.created_by,
		coalesce(d.currency, '') AS currency, coalesce(c.exponent, 0) AS exponent, d.journal_entry_id, d.journal_entry_year, d.journal_entry_number,
		d.reference, d.reason_code, (SELECT json_agg(json_build_object('line_no', m.line_no, 'item_no', m.item_no, 'material_id', m.material_id, 'plant_id', m.plant_id,
				'storage_location_id', m.storage_location_id, 'quantity', trim_scale(m.quantity)::text,
				'entry_quantity', trim_scale(m.entry_quantity)::text, 'entry_unit', m.entry_uom_code, 'cost_center_id', m.cost_center_id,
				'amount', m.amount, 'difference', m.difference, 'in_transit', m.in_transit, 'batch_id', m.batch_id, 'reason_code', m.reason_code,
				'stock_type', m.stock_type, 'customer_id', m.customer_id, 'item_key', m.item_key,
				'batch_number', (SELECT b.number FROM inventory.batch b WHERE b.tenant_id = m.tenant_id AND b.id = m.batch_id),
				'serial_numbers', (SELECT json_agg(s.number ORDER BY s.number COLLATE "C") FROM inventory.movement_serial ms
					JOIN inventory.serial s ON s.tenant_id = ms.tenant_id AND s.id = ms.serial_id
					WHERE ms.tenant_id = m.tenant_id AND ms.material_document_id = m.material_document_id AND ms.line_no = m.line_no),
				'via_transit', EXISTS (SELECT FROM inventory.movement_serial ms WHERE ms.tenant_id = m.tenant_id
					AND ms.material_document_id = m.material_document_id AND ms.line_no = m.line_no AND ms.via_transit),
				'transit_document_id', (SELECT ms.transit_document_id FROM inventory.movement_serial ms WHERE ms.tenant_id = m.tenant_id
					AND ms.material_document_id = m.material_document_id AND ms.line_no = m.line_no LIMIT 1)) ORDER BY m.line_no)
			FROM inventory.movement m WHERE m.tenant_id = d.tenant_id AND m.material_document_id = d.id) AS lines
	FROM inventory.material_document d
	LEFT JOIN inventory.material_document o ON o.tenant_id = d.tenant_id AND o.id = d.reversal_of_id
	LEFT JOIN inventory.material_document r ON r.tenant_id = d.tenant_id AND r.reversal_of_id = d.id
	LEFT JOIN ref.currency c ON c.code = d.currency`

func scanDocument(row pgx.Row) (Document, error) {
	var d Document
	err := row.Scan(&d.ID, &d.LegalEntityID, &d.FiscalYear, &d.Number, &d.MovementType, &d.PostingDate, &d.HeaderText, &d.ReversalOfID,
		&d.ReversalOfNumber, &d.ReversedByID, &d.ReversedByNumber, &d.CreatedAt, &d.CreatedBy, &d.Currency, &d.Exponent, &d.EntryID, &d.EntryYear,
		&d.EntryNumber, &d.Reference, &d.ReasonCode, &d.Lines)
	return d, errs.Wrapf(err, "scan material document")
}

// load reads a material document of a company the caller may act in;
// another company's is not found.
func load(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Document, error) {
	access, err := authz.Companies(ctx)
	if err != nil {
		return Document{}, fmt.Errorf("inventory: company access for material document %s: %w", id, err)
	}
	d, err := scanDocument(tx.QueryRow(ctx, documentSelect+` WHERE d.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !access.Allows(d.LegalEntityID)) {
		return Document{}, problem.NotFoundOf("material document")
	}
	if err != nil {
		return Document{}, fmt.Errorf("inventory: read material document %s: %w", id, err)
	}
	return d, nil
}
