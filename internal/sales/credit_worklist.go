package sales

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/clock"
	"github.com/mustie7iy/agentic-erp/internal/platform/currency"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// blockedOrder is an order on the credit block worklist (ADR-0066, As
// built T77e): what the worklist shows of it and the record of its block,
// whose amounts are nil for an order blocked before the record kept them
// (migration 000538).
type blockedOrder struct {
	ID         uuid.UUID
	Number     string
	Version    int32
	OrderDate  time.Time
	CustomerID uuid.UUID
	PayerID    uuid.UUID // whose limit blocked it (V251 billing)
	Currency   string
	Exponent   int
	BlockedAt  time.Time
	Gross      *money.Minor
	Local      *money.Minor
}

// blockedOrders reads a company's ($1) confirmed orders blocked for
// credit, of one customer ($2) or all and of one payer ($3, whose limit
// blocked them; V251 billing) or all, by the partial index
// sales_order_credit_blocked. The id it keys its page by is the order's,
// the only table with one.
const blockedOrders = `SELECT o.id, o.document_number, o.version, o.order_date, o.customer_id, coalesce(o.payer_id, o.customer_id), o.currency,
		c.exponent, o.credit_blocked_at,
		o.credit_block_gross, o.credit_block_gross_local
	FROM sales.sales_order o JOIN ref.currency c ON c.code = o.currency
	WHERE o.legal_entity_id = $1 AND o.status = 'confirmed' AND o.credit_block = 'blocked' AND ($2::uuid IS NULL OR o.customer_id = $2)
		AND ($3::uuid IS NULL OR coalesce(o.payer_id, o.customer_id) = $3)`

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
	le, err := e.worklistCompany(ctx, params.LegalEntityID)
	if err != nil {
		return nil, err
	}
	page, next, err := e.blockedPage(ctx, tx, le, params)
	if err != nil {
		return nil, err
	}
	today, err := e.today(ctx, le.Code)
	if err != nil {
		return nil, err
	}
	exp, err := currency.Exponent(ctx, tx, le.LocalCurrency, nil) // a legal entity's currency exists
	if err != nil {
		return nil, fmt.Errorf("sales: currency of company %s: %w", le.Code, err)
	}
	ids := make([]uuid.UUID, 0, 2*len(page))
	for _, b := range page {
		ids = append(ids, b.CustomerID, b.PayerID)
	}
	names, err := e.Partners.Names(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("sales: customers of the credit block worklist of company %s: %w", le.Code, err)
	}
	out := &gen.CreditBlockWorklist{LegalEntityID: le.ID, CompanyCode: le.Code, CompanyName: le.Name, Currency: le.LocalCurrency,
		Today: today.Date, TimeZone: today.Zone.String(), Items: make([]gen.CreditBlockedSalesOrder, len(page))}
	if next != "" {
		out.NextPageToken = gen.NewOptString(next)
	}
	for i, b := range page {
		out.Items[i] = blockedAPI(b, names, today, le.LocalCurrency, exp)
	}
	return out, nil
}

// worklistCompany is the worklist's legal entity, one the caller may act
// in; another, or one the directory does not know, is not found.
func (e *Endpoints) worklistCompany(ctx context.Context, id uuid.UUID) (tenancy.Entity, error) {
	access, err := authz.Companies(ctx)
	if err != nil {
		return tenancy.Entity{}, fmt.Errorf("sales: company access for the credit block worklist: %w", err)
	}
	le, ok, err := e.LegalEntities.Entity(ctx, id)
	if err != nil {
		return tenancy.Entity{}, fmt.Errorf("sales: company of the credit block worklist %s: %w", id, err)
	}
	if !ok || !access.Allows(id) {
		return tenancy.Entity{}, problem.NotFoundOf("legal entity")
	}
	return le, nil
}

// blockedPage reads one page of the company's blocked orders and the
// token of the next. The token is bound to the company, the customer
// filter (the nil id for none) and the order.
func (e *Endpoints) blockedPage(ctx context.Context, tx pgx.Tx, le tenancy.Entity, params gen.GetCreditBlockWorklistParams) ([]blockedOrder, string, error) {
	customer, payer := apitypes.Ptr[uuid.UUID](params.CustomerID), apitypes.Ptr[uuid.UUID](params.PayerID)
	bound := fmt.Sprintf("getCreditBlockWorklist|%s|%s", le.ID, params.CustomerID.Or(uuid.Nil))
	if payer != nil { // a token of a list without the payer filter stays bound as before it
		bound += "|" + payer.String()
	}
	ks, err := e.Pages.Keyset(blockedSort, bound,
		apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, "", fmt.Errorf("sales: page of the credit block worklist: %w", err)
	}
	query, args := ks.SQL(blockedOrders, []any{le.ID, customer, payer})
	rows, _ := tx.Query(ctx, query, args...)
	found, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (blockedOrder, error) {
		var b blockedOrder
		return b, r.Scan(&b.ID, &b.Number, &b.Version, &b.OrderDate, &b.CustomerID, &b.PayerID, &b.Currency, &b.Exponent, &b.BlockedAt, &b.Gross, &b.Local)
	})
	if err != nil {
		return nil, "", fmt.Errorf("sales: read the credit block worklist of company %s: %w", le.Code, err)
	}
	page, next := pagination.Page(ks, found, func(b blockedOrder) (string, uuid.UUID) { return pagination.Instant(b.BlockedAt), b.ID })
	return page, next, nil
}

// blockedAPI is a blocked order as the worklist gives it, with its
// customer's and its payer's numbers and names (names; the payer's limit
// is the one it is blocked over, V251 billing): its age is the company's date today less
// the company's date it was blocked on, both at midnight UTC as
// clock.DayIn gives them, so whole days apart. A block dated after today
// (the database's clock ahead of the application's, for a block a server
// of the previous version wrote; migration 000538) is 0 days old.
func blockedAPI(b blockedOrder, names map[uuid.UUID]partner.Named, today config.CompanyDay, companyCurrency string, exp int) gen.CreditBlockedSalesOrder {
	on := clock.DayIn(b.BlockedAt, today.Zone)
	customer, payer := names[b.CustomerID], names[b.PayerID]
	out := gen.CreditBlockedSalesOrder{SalesOrderID: b.ID, DocumentNumber: b.Number, Version: b.Version, OrderDate: b.OrderDate,
		CustomerID: b.CustomerID, CustomerNumber: customer.Number, CustomerName: customer.Name, PayerID: gen.NewOptUUID(b.PayerID),
		PayerNumber: gen.NewOptString(payer.Number), PayerName: gen.NewOptString(payer.Name), BlockedAt: b.BlockedAt, BlockedOn: on,
		AgeDays: int32(max(0, today.Date.Sub(on)/(24*time.Hour)))}
	if b.Gross != nil && b.Local != nil { // the record keeps both or neither (sales_order_credit_block_record)
		out.GrossAmount = gen.NewOptMoney(apitypes.Money(*b.Gross, b.Currency, b.Exponent))
		out.CompanyGrossAmount = gen.NewOptMoney(apitypes.Money(*b.Local, companyCurrency, exp))
	}
	return out
}
