package receivables

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// documentList is a list of a customer document (down payments, refunds)
// filtered as their operations filter it: by company, customer and status,
// in the companies the caller may act in.
type documentList[T, X, A any] struct {
	op    string          // the operation, which scopes the page token
	sort  pagination.Sort // the sortable fields
	query string          // the select, the document's alias d
	scan  func(pgx.Row) (T, error)
	key   func(T) (string, uuid.UUID)                       // the row's sort key and id
	refs  func(*Endpoints, context.Context, []T) (X, error) // what the page's rows name
	toAPI func(T, X) A                                      // a row as the API gives it
}

// documentFilter is what such a list is filtered and paged by, as each
// list's own parameters give it.
type documentFilter struct {
	legalEntity, customer gen.OptUUID
	status                string
	orderBy, pageToken    gen.OptString
	pageSize              gen.OptInt32
}

// page lists one page, filtered by f.
func (l documentList[T, X, A]) page(ctx context.Context, e *Endpoints, f documentFilter) ([]A, gen.OptString, error) {
	return l.pageOf(ctx, e, f, ownFilter{})
}

// ownFilter is one more filter of a list's own: a condition on the
// document d, a constant of the code naming $6, its value, and the value
// as a page token's scope names it.
type ownFilter struct {
	condition string
	value     any
	scope     string
}

// pageOf is page with one more filter of the list's own.
func (l documentList[T, X, A]) pageOf(ctx context.Context, e *Endpoints, f documentFilter, own ownFilter) ([]A, gen.OptString, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, gen.OptString{}, err
	}
	le, customer := apitypes.Ptr[uuid.UUID](f.legalEntity), apitypes.Ptr[uuid.UUID](f.customer)
	filter := fmt.Sprintf("%s|%s|%s|%s", l.op, le, customer, f.status)
	if own.condition != "" { // a list without one keeps the page tokens it gave
		filter += "|" + own.scope
	}
	ks, err := e.Pages.Keyset(l.sort, filter, apitypes.Page(f.orderBy, f.pageSize, f.pageToken))
	if err != nil {
		return nil, gen.OptString{}, err
	}
	access, err := authz.Companies(ctx)
	if err != nil {
		return nil, gen.OptString{}, fmt.Errorf("receivables: company access: %w", err)
	}
	args := []any{access.All, access.IDs, le, customer, f.status}
	also := ""
	if own.condition != "" {
		also, args = " AND "+own.condition, append(args, own.value)
	}
	q, args := ks.SQL(l.query+` WHERE ($1 OR d.legal_entity_id = ANY($2)) AND ($3::uuid IS NULL OR d.legal_entity_id = $3)
		AND ($4::uuid IS NULL OR d.customer_id = $4) AND ($5 = '' OR d.status = $5)`+also, args)
	rows, _ := tx.Query(ctx, q, args...)
	ts, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (T, error) { return l.scan(r) })
	if err != nil {
		return nil, gen.OptString{}, fmt.Errorf("receivables: %s: %w", l.op, err)
	}
	return apitypes.PageWith(ks, ts, l.key, func(ts []T) (X, error) { return l.refs(e, ctx, ts) }, l.toAPI)
}
