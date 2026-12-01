package sales

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/clock"
	"github.com/mustie7iy/agentic-erp/internal/platform/currency"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// blockedOrder is an order on the credit block worklist (ADR-0066, As
// built T77e): what the worklist shows of it and the record of its block,
// whose amounts are nil for an order blocked before the record kept them
// (migration 000527).
type blockedOrder struct {
	ID         uuid.UUID
	Number     string
	Version    int32
	OrderDate  time.Time
	CustomerID uuid.UUID
	Currency   string
	Exponent   int
	BlockedAt  time.Time
	Gross      *money.Minor
	Local      *money.Minor
}

// blockedOrders reads a company's ($1) confirmed orders blocked for
// credit, of one customer ($2) or all, by the partial index
// sales_order_credit_blocked. The id it keys its page by is the order's,
// the only table with one.
const blockedOrders = `SELECT o.id, o.document_number, o.version, o.order_date, o.customer_id, o.currency, c.exponent, o.credit_blocked_at,
		o.credit_block_gross, o.credit_block_gross_local
	FROM sales.sales_order o JOIN ref.currency c ON c.code = o.currency
	WHERE o.legal_entity_id = $1 AND o.status = 'confirmed' AND o.credit_block = 'blocked' AND ($2::uuid IS NULL OR o.customer_id = $2)`

// blockedSort is the worklist's order: by default the longest blocked
// first.
var blockedSort = pagination.Sort{Default: "blocked_at", Fields: []pagination.Field{{Name: "blocked_at", Column: "o.credit_blocked_at", Type: "timestamptz"}}}

// GetCreditBlockWorklist implements GET /v1/credit-block-worklist: a
// company's orders blocked for credit, the longest blocked first, each
// with its gross value as its block recorded it and its age in days, the
// company's date today less the company's date it was blocked on. A
// legal entity the caller cannot act in is not found, so ids cannot be
// probed.
func (e *Endpoints) GetCreditBlockWorklist(ctx context.Context, params gen.GetCreditBlockWorklistParams) (gen.GetCreditBlockWorklistRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	access, err := authz.Companies(ctx)
	if err != nil {
		return nil, fmt.Errorf("sales: company access for the credit block worklist: %w", err)
	}
	le, ok, err := e.LegalEntities.Entity(ctx, params.LegalEntityID)
	if err != nil {
		return nil, fmt.Errorf("sales: company of the credit block worklist %s: %w", params.LegalEntityID, err)
	}
	if !ok || !access.Allows(params.LegalEntityID) {
		return nil, problem.NotFoundOf("legal entity")
	}
	customer := apitypes.Ptr[uuid.UUID](params.CustomerID)
	ks, err := e.Pages.Keyset(blockedSort, fmt.Sprintf("getCreditBlockWorklist|%s|%s", params.LegalEntityID, customer),
		apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, fmt.Errorf("sales: page of the credit block worklist: %w", err)
	}
	query, args := ks.SQL(blockedOrders, []any{params.LegalEntityID, customer})
	rows, _ := tx.Query(ctx, query, args...)
	found, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (blockedOrder, error) {
		var b blockedOrder
		return b, r.Scan(&b.ID, &b.Number, &b.Version, &b.OrderDate, &b.CustomerID, &b.Currency, &b.Exponent, &b.BlockedAt, &b.Gross, &b.Local)
	})
	if err != nil {
		return nil, fmt.Errorf("sales: read the credit block worklist of company %s: %w", le.Code, err)
	}
	page, next := pagination.Page(ks, found, func(b blockedOrder) (string, uuid.UUID) { return pagination.Instant(b.BlockedAt), b.ID })
	today, err := e.today(ctx, le.Code)
	if err != nil {
		return nil, err
	}
	exp, err := currency.Exponent(ctx, tx, le.LocalCurrency, nil) // a legal entity's currency exists
	if err != nil {
		return nil, fmt.Errorf("sales: currency of company %s: %w", le.Code, err)
	}
	out := &gen.CreditBlockWorklist{LegalEntityID: le.ID, CompanyCode: le.Code, CompanyName: le.Name, Currency: le.LocalCurrency,
		Today: today.Date, TimeZone: today.Zone.String(), Items: make([]gen.CreditBlockedSalesOrder, len(page))}
	if next != "" {
		out.NextPageToken = gen.NewOptString(next)
	}
	ids := make([]uuid.UUID, len(page))
	for i, b := range page {
		ids[i] = b.CustomerID
	}
	names, err := e.Partners.Names(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("sales: customers of the credit block worklist of company %s: %w", le.Code, err)
	}
	for i, b := range page {
		out.Items[i] = blockedAPI(b, names[b.CustomerID].Number, names[b.CustomerID].Name, today.Date, today.Zone, le.LocalCurrency, exp)
	}
	return out, nil
}

// blockedAPI is a blocked order as the worklist gives it: its age is the
// company's date today less the company's date it was blocked on, both
// at midnight UTC as clock.DayIn gives them. A block dated after today
// (the database's clock ahead of the application's, for a block a server
// of the previous version wrote; migration 000527) is 0 days old.
func blockedAPI(b blockedOrder, number, name string, today time.Time, zone *time.Location, companyCurrency string, exp int) gen.CreditBlockedSalesOrder {
	on := clock.DayIn(b.BlockedAt, zone)
	out := gen.CreditBlockedSalesOrder{SalesOrderID: b.ID, DocumentNumber: b.Number, Version: b.Version, OrderDate: b.OrderDate,
		CustomerID: b.CustomerID, CustomerNumber: number, CustomerName: name, BlockedAt: b.BlockedAt, BlockedOn: on,
		AgeDays: int32(max(0, today.Sub(on).Hours()/24))}
	if b.Gross != nil && b.Local != nil { // the record keeps both or neither (sales_order_credit_block_record)
		out.GrossAmount = gen.NewOptMoney(apitypes.Money(*b.Gross, b.Currency, b.Exponent))
		out.CompanyGrossAmount = gen.NewOptMoney(apitypes.Money(*b.Local, companyCurrency, exp))
	}
	return out
}
