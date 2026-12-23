package sales

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/config"
)

// InvoiceLate is the warning of a billing document issued after the last
// day its company's tax date rule gives for the invoice of its supply
// (ADR-0067 As built V294).
const InvoiceLate = "invoice_late"

// TaxDateWarning is what the company's tax date rule warned of when a
// billing document was created (V294): a warning, never a refusal. The
// source and whether the rule waits for the tax specialist are the
// rule's then, kept with the document.
type TaxDateWarning struct {
	Code           string    `json:"code"`
	SupplyDate     time.Time `json:"supply_date"`
	DueBy          time.Time `json:"due_by"`
	Source         string    `json:"source"`
	PendingSignOff bool      `json:"pending_sign_off"`
}

// taxDating is a billing document's tax date, the first goods issue or
// delivery of what it bills (nil when it bills nothing delivered) and
// the warnings the rule gives.
type taxDating struct {
	date     time.Time
	supply   *time.Time
	warnings []TaxDateWarning
}

// dated is the tax dating of a document billed on billing whose first
// supply is supply, by the company's rule r (nil: none). Under
// earliest_supply the tax date is the earlier of the two (the UAE's date
// of supply), else the billing date (Canada's invoice date). An invoice
// billed after the rule's last day for its supply is warned of; a billing
// date before the supply, which a given billing date may be, is neither
// moved nor warned of.
func dated(r *config.TaxDateRule, billing time.Time, supply *time.Time) taxDating {
	d := taxDating{date: billing, supply: supply, warnings: []TaxDateWarning{}}
	if r == nil || supply == nil {
		return d
	}
	if r.Basis == config.TaxDateEarliestSupply && supply.Before(billing) {
		d.date = *supply
	}
	if r.LateInvoice == nil {
		return d
	}
	if due := r.LateInvoice.DueBy(*supply); billing.After(due) {
		d.warnings = append(d.warnings, TaxDateWarning{Code: InvoiceLate, SupplyDate: *supply, DueBy: due, Source: r.Source, PendingSignOff: r.PendingSignOff})
	}
	return d
}

// dateTax is the tax dating of a billing document of the order dated
// billing with the items, by the company's tax date rule (config
// tax_settings.tax_date, from its country pack).
func (e *Endpoints) dateTax(ctx context.Context, tx pgx.Tx, company string, o Order, items []BillingItem, billing time.Time) (taxDating, error) {
	doc, _, err := e.Settings.Document(ctx)
	if err != nil {
		return taxDating{}, fmt.Errorf("sales: tax date rule of company %s: %w", company, err)
	}
	var rule *config.TaxDateRule
	if co := doc.Company(company); co != nil {
		rule = co.TaxSettings.TaxDate
	}
	supply, err := firstSupply(ctx, tx, o, items)
	if err != nil {
		return taxDating{}, err
	}
	return dated(rule, billing, supply), nil
}

// firstSupply is the first goods issue or confirmed delivery of the
// quantities the items bill, nil when they bill nothing delivered. Each
// order item's deliveries that are not reversed are taken first in, first
// billed, by date and number: the quantity earlier documents billed of
// the item (its billed quantity) covers its earliest deliveries, and this
// document's quantity starts in the first delivery that quantity does not
// cover. A reversed delivery delivered nothing billed (the billed
// quantity never exceeds what is delivered), so it is left out.
func firstSupply(ctx context.Context, tx pgx.Tx, o Order, items []BillingItem) (*time.Time, error) {
	billed := make(map[int32]string, len(o.Items))
	for _, it := range o.Items {
		billed[it.ItemNo] = it.Billed
	}
	nos, before := make([]int32, len(items)), make([]string, len(items))
	for i, it := range items {
		nos[i], before[i] = it.OrderItemNo, billed[it.OrderItemNo]
	}
	var day *time.Time
	err := tx.QueryRow(ctx, `SELECT min(x.day) FROM (
			SELECT i.order_item_no, d.delivery_date AS day,
				sum(i.quantity) OVER (PARTITION BY i.order_item_no ORDER BY d.delivery_date, d.delivery_no) AS upto
			FROM sales.delivery_item i JOIN sales.delivery d ON d.tenant_id = i.tenant_id AND d.id = i.delivery_id
			WHERE i.sales_order_id = $1
				AND NOT EXISTS (SELECT FROM sales.delivery_reversal r WHERE r.tenant_id = d.tenant_id AND r.delivery_id = d.id)) x
		JOIN unnest($2::int[], $3::numeric[]) AS b(no, billed) ON b.no = x.order_item_no
		WHERE x.upto > b.billed`, o.ID, nos, before).Scan(&day)
	if err != nil {
		return nil, fmt.Errorf("sales: first delivery billed of sales order %s: %w", o.ID, err)
	}
	return day, nil
}
