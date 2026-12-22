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
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, gen.OptString{}, err
	}
	le, customer := apitypes.Ptr[uuid.UUID](f.legalEntity), apitypes.Ptr[uuid.UUID](f.customer)
	ks, err := e.Pages.Keyset(l.sort, fmt.Sprintf("%s|%s|%s|%s", l.op, le, customer, f.status), apitypes.Page(f.orderBy, f.pageSize, f.pageToken))
	if err != nil {
		return nil, gen.OptString{}, err
	}
	access, err := authz.Companies(ctx)
	if err != nil {
		return nil, gen.OptString{}, fmt.Errorf("receivables: company access: %w", err)
	}
	q, args := ks.SQL(l.query+` WHERE ($1 OR d.legal_entity_id = ANY($2)) AND ($3::uuid IS NULL OR d.legal_entity_id = $3)
		AND ($4::uuid IS NULL OR d.customer_id = $4) AND ($5 = '' OR d.status = $5)`, []any{access.All, access.IDs, le, customer, f.status})
	rows, _ := tx.Query(ctx, q, args...)
	ts, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (T, error) { return l.scan(r) })
	if err != nil {
		return nil, gen.OptString{}, fmt.Errorf("receivables: %s: %w", l.op, err)
	}
	return apitypes.PageWith(ks, ts, l.key, func(ts []T) (X, error) { return l.refs(e, ctx, ts) }, l.toAPI)
}
