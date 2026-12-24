package sales

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// quotationChangeInput is a revision request as the domain takes it.
func quotationChangeInput(req *gen.QuotationChangeRequest) QuotationChangeInput {
	in := QuotationChangeInput{Reason: apitypes.Ptr[string](req.Reason), ValidUntil: apitypes.Ptr[time.Time](req.ValidUntil),
		Items: make([]ItemChangeInput, len(req.Items)), NewItems: itemInputs(req.NewItems), Removed: req.RemovedItems,
		Reprice: req.Reprice.Or(false)}
	for i, it := range req.Items {
		in.Items[i] = ItemChangeInput{ItemNo: it.ItemNo, Quantity: &it.Quantity.Value, Unit: &it.Quantity.Unit}
	}
	return in
}

// ChangeQuotation implements POST /v1/quotations/{id}:change. It answers
// as accepting does: the generated response is the one type.
func (e *Endpoints) ChangeQuotation(ctx context.Context, req *gen.QuotationChangeRequest, params gen.ChangeQuotationParams) (gen.ChangeQuotationRes, error) {
	q, err := e.ReviseQuotation(ctx, params.ID, etag.IfMatch(params.IfMatch), quotationChangeInput(req))
	if err != nil {
		return nil, err
	}
	out, err := e.answered(ctx, q)
	if err != nil {
		return nil, err
	}
	return &gen.AcceptQuotationOKHeaders{ETag: gen.NewOptString(etag.Format(q.Version)), Response: out}, nil
}

// revisionAPI is a revision of a quotation as the API gives it, its
// amounts in the quotation's currency of minor-unit digits exp.
func revisionAPI(r QuotationRevision, currency string, exp int) gen.QuotationRevision {
	amount := func(m money.Minor) gen.Money { return apitypes.Money(m, currency, exp) }
	out := gen.QuotationRevision{ID: r.ID, Revision: r.No, QuotationID: r.QuotationID, Version: r.Version, Reason: apitypes.OptString(r.Reason),
		NetAmountBefore: amount(r.NetBefore), NetAmountAfter: amount(r.NetAfter), ValidUntilBefore: r.ValidBefore, ValidUntilAfter: r.ValidAfter,
		Items: make([]gen.QuotationRevisionItem, len(r.Items)), CreatedAt: r.CreatedAt, CreatedBy: r.CreatedBy,
		CreatedByName: r.CreatedByName}
	for i, it := range r.Items {
		out.Items[i] = gen.QuotationRevisionItem{ItemNo: it.ItemNo, Change: it.Kind, QuantityBefore: gen.Quantity{Value: it.QuantityBefore, Unit: it.Unit},
			QuantityAfter: gen.Quantity{Value: it.QuantityAfter, Unit: it.Unit}, UnitPriceBefore: amount(it.UnitPriceBefore),
			UnitPriceAfter: amount(it.UnitPriceAfter), PriceUnitBefore: it.PriceUnitBefore, PriceUnitAfter: it.PriceUnitAfter,
			NetAmountBefore: amount(it.NetBefore), NetAmountAfter: amount(it.NetAfter), ItemKey: apitypes.OptString(it.ItemKey),
			MaterialID: apitypes.OptUUID(it.MaterialID), Description: it.Description}
	}
	return out
}

var revisionSort = pagination.Sort{Default: "revision", Fields: []pagination.Field{{Name: "revision", Column: "r.revision", Type: "integer"}}}

// ListQuotationRevisions implements GET /v1/quotations/{id}/revisions: the
// revisions of a quotation of a company the caller may act in, by number.
func (e *Endpoints) ListQuotationRevisions(ctx context.Context, params gen.ListQuotationRevisionsParams) (gen.ListQuotationRevisionsRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	q, err := quotation(ctx, tx, params.ID, false)
	if err != nil {
		return nil, err
	}
	ks, err := e.Pages.Keyset(revisionSort, "listQuotationRevisions|"+q.ID.String(), apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, fmt.Errorf("sales: page of the revisions of quotation %s: %w", q.ID, err)
	}
	query, args := ks.SQL(revisionSelect+` WHERE r.quotation_id = $1`, []any{q.ID})
	rows, _ := tx.Query(ctx, query, args...)
	found, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (QuotationRevision, error) { return scanRevision(r) })
	if err != nil {
		return nil, fmt.Errorf("sales: list the revisions of quotation %s: %w", q.ID, err)
	}
	items, next := apitypes.PageOf(ks, found, func(r QuotationRevision) (string, uuid.UUID) { return strconv.Itoa(int(r.No)), r.ID },
		func(r QuotationRevision) gen.QuotationRevision { return revisionAPI(r, q.Currency, q.Exponent) })
	return &gen.QuotationRevisionPage{Items: items, NextPageToken: next}, nil
}
