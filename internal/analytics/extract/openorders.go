package extract

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/money"
)

// The open orders (dataset open_orders v1; ADR-0044 As built, open
// orders): what is not yet delivered of the items of confirmed sales
// orders, as the semantic layer's database path reads it from
// /v1/sales-orders, held to it by the parity test. An item's open value
// is its net value less the share of its delivered quantity, the share a
// billing document bills (money.Remainder); it is due on its own
// requested delivery date (V253), else its order's, else on its order
// date, and past due when
// that day is before its company's date at the run's as_of, in the
// company's time zone by the active configuration, as
// getLegalEntityToday tells the database path. A delivery, an order's
// change or cancellation, a customer's rename and a time zone's change
// all mark the tenant due (sales, partner, config), so the snapshot is
// rewritten by the next run.

// openOrderRow is a row of dataset open_orders v1
// (analytics/datasets/v1/open_orders.yaml).
type openOrderRow struct {
	TenantID     uuid.UUID   `parquet:"tenant_id,uuid"`
	OrderID      uuid.UUID   `parquet:"order_id,uuid"`
	ItemNo       int32       `parquet:"item_no"`
	Company      string      `parquet:"company"`
	DueDate      int32       `parquet:"due_date,date"`
	PastDue      bool        `parquet:"past_due"`
	Customer     string      `parquet:"customer"`
	CustomerName string      `parquet:"customer_name"`
	ItemKey      *string     `parquet:"item_key,optional"`
	AmountMinor  money.Minor `parquet:"amount_minor"`
	Currency     string      `parquet:"currency"`
	Exponent     int32       `parquet:"exponent"`
}

// openOrdersSQL reads the items of confirmed orders that stand and are not
// delivered in full, in the month order of their due days, then by order
// and item, so the same rows always give the same file. The customer's
// name is the one /v1/business-partners shows (partnerName). A draft or
// cancelled order and an item removed from its order (T78e) are left out.
const openOrdersSQL = `SELECT o.tenant_id, o.id, i.item_no, le.code,
		coalesce(i.requested_delivery_date, o.requested_delivery_date, o.order_date) AS due_date, bp.number, ` + partnerName + `,
		i.item_key, i.net_amount, i.quantity::text, i.delivered_quantity::text, o.currency, c.exponent
	FROM sales.sales_order o
	JOIN sales.sales_order_item i ON i.tenant_id = o.tenant_id AND i.sales_order_id = o.id
	JOIN tenancy.legal_entity le ON le.tenant_id = o.tenant_id AND le.id = o.legal_entity_id
	JOIN partner.business_partner bp ON bp.tenant_id = o.tenant_id AND bp.id = o.customer_id
	JOIN ref.currency c ON c.code = o.currency
	WHERE o.status = 'confirmed' AND i.removed_in_change IS NULL AND i.delivered_quantity < i.quantity
	ORDER BY due_date, o.id, i.item_no`

// companyZonesSQL reads the active configuration's companies by code and
// time zone ("" for none): no row when the tenant has no active
// configuration, one of no code ("") when it has no company.
const companyZonesSQL = `SELECT coalesce(c->>'code', ''), coalesce(c->>'time_zone', '')
	FROM config.active_version a JOIN config.config_version v ON v.tenant_id = a.tenant_id AND v.number = a.number
	LEFT JOIN LATERAL jsonb_array_elements(v.document->'companies') c ON true
	ORDER BY 1`

// errNotBootstrapped refuses an open order of a tenant without an active
// configuration, whose company's date cannot be told, as the API's
// getLegalEntityToday refuses it (409 config.not_bootstrapped).
var errNotBootstrapped = errors.New("the tenant has no active configuration to tell its companies' dates by")

func (r *run) openOrders(ctx context.Context, tx pgx.Tx) error {
	companies, err := companyZones(ctx, tx)
	if err != nil {
		return err
	}
	dayOf := companyDays(companies, r.asOf)
	var l openOrderRow
	var due time.Time
	var quantity, delivered string
	var exponent int16
	return snapshot(ctx, tx, r, "open_orders", openOrdersSQL, []any{&l.TenantID, &l.OrderID, &l.ItemNo, &l.Company, &due, &l.Customer, &l.CustomerName,
		&l.ItemKey, &l.AmountMinor, &quantity, &delivered, &l.Currency, &exponent}, func() (openOrderRow, string, error) {
		row := l
		l.ItemKey = nil // the scan may reuse a non-nil pointer, which row holds
		pastDue, err := dayOf(row.Company, due)
		if err == nil {
			// The database keeps what is delivered below what is ordered
			// here, and an ordered quantity above zero: the remainder is in
			// range.
			row.AmountMinor, err = money.Remainder(row.AmountMinor, money.ParseRat(delivered), money.ParseRat(quantity))
		}
		if err != nil {
			return row, "", fmt.Errorf("open order %s item %d: %w", row.OrderID, row.ItemNo, err)
		}
		row.DueDate, row.PastDue, row.Exponent = days(due), pastDue, int32(exponent)
		return row, due.Format(monthLayout), nil
	})
}

// companyZones reads the active configuration's companies by code and
// time zone; none when the tenant has no active configuration.
func companyZones(ctx context.Context, tx pgx.Tx) ([]config.Company, error) {
	rows, _ := tx.Query(ctx, companyZonesSQL)
	companies, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (config.Company, error) {
		var c config.Company
		return c, r.Scan(&c.Code, &c.TimeZone)
	})
	if err != nil {
		return nil, fmt.Errorf("companies' time zones: %w", err)
	}
	return companies, nil
}

// companyDays judges whether a day is past due for a company: before the
// company's date at instant asOf, as config.Config.CompanyDay tells it
// (UTC's for a company the configuration does not have or that sets no
// zone), so a day due today is not yet past due. Without companies, the
// tenant has no active configuration and is refused (errNotBootstrapped).
func companyDays(companies []config.Company, asOf time.Time) func(company string, due time.Time) (bool, error) {
	if len(companies) == 0 {
		return func(string, time.Time) (bool, error) { return false, errNotBootstrapped }
	}
	doc := &config.Config{Companies: companies}
	return func(company string, due time.Time) (bool, error) {
		d, err := doc.CompanyDay(company, asOf)
		return due.Before(d.Date), err
	}
}
