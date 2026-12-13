package web

import (
	"context"
	"net/http"
	"net/url"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The retirements' and the transfers' lists (ADR-0057 §8, T57g, T57h):
// every document of the companies the person may act in, or a company's,
// or an asset's (an asset's page may link here by ui.FieldAsset), the
// latest posting first, by status. A person who may post is offered the
// form that retires or transfers an asset, the asset's own when the list
// is an asset's.

// assetRetFilter is a list's query as the API takes it: the company, the
// asset, the status and the page.
type assetRetFilter struct {
	company, asset gen.OptUUID
	status, page   string
}

// assetRetRows are a page of a list's documents as rows, the next page's
// token, and whether the answer was a page at all.
type assetRetRows struct {
	rows []ui.AssetRetRow
	next gen.OptString
	ok   bool
}

// assetRetOrder is the lists' order: the latest posting first.
var assetRetOrder = gen.NewOptString("posting_date desc")

// paging sets a list's status and page token, none when empty.
func (f assetRetFilter) paging(status, token *gen.OptString) {
	setString(status, f.status)
	setString(token, f.page)
}

// assetRetRowsOf are a page's documents as rows, with its next page.
func assetRetRowsOf[T any](items []T, row func(T) ui.AssetRetRow, next gen.OptString) assetRetRows {
	rows := make([]ui.AssetRetRow, 0, len(items))
	for _, it := range items {
		rows = append(rows, row(it))
	}
	return assetRetRows{rows: rows, next: next, ok: true}
}

// assetRetRead reads a page of a list's documents; the API's answer and
// error besides, which say why when it was no page.
type assetRetRead func(ctx context.Context, f assetRetFilter) (assetRetRows, any, error)

// assetRetListing is one of the two lists: its operation, its addresses
// (the list with a query, the form and an asset's form), its view, its
// title and its read.
type assetRetListing struct {
	op      string
	list    func(url.Values) string
	newPath string
	newFor  func(string) string
	view    func(ui.Shell, ui.AssetRetList) templ.Component
	title   i18n.Key
	current string
	read    assetRetRead
}

// assetRetList renders the list the listing names: a filter in the
// address that is not a valid id is said in the table's place (400), as
// is the API's refusal of the page with its status.
func (s *Server) assetRetList(w http.ResponseWriter, r *http.Request, p *person, k assetRetListing) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	l := ui.AssetRetList{Tabs: assetRetStatusTabs(q, k.list), Status: q.Get(ui.FieldStatus), Companies: companyOptions(s.companies(r.Context(), m),
		q.Get(ui.FieldCompany))}
	f := assetRetFilter{status: l.Status, page: q.Get(ui.FieldPage)}
	company, companyOK := idParam(q.Get(ui.FieldCompany))
	asset, assetOK := idParam(q.Get(ui.FieldAsset))
	f.company, f.asset = company, asset
	if m.may(permPostAssets) {
		l.New = k.newPath
		if asset.Set {
			l.New = k.newFor(asset.Value.String())
		}
	}
	status := http.StatusOK
	if l.Invalid = !companyOK || !assetOK; l.Invalid {
		status = http.StatusBadRequest
	} else {
		got, res, err := k.read(r.Context(), f)
		if !got.ok {
			prob, show := s.refusal(w, r, p, k.op, res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.AssetRetProblems, i18n.AssetRetListRefused, prob, m), int(prob.Status)
		}
		l.Rows, l.More = got.rows, nextList(k.list, q, got.next)
	}
	s.render(w, r, status, k.view(s.page(k.title, k.current, p, m), l))
}

// assetRetRetirements is the retirements' list.
func (s *Server) assetRetRetirements(w http.ResponseWriter, r *http.Request, p *person) {
	s.assetRetList(w, r, p, assetRetListing{op: "listAssetRetirements", list: ui.RetirementsFor, newPath: ui.NewRetirementPath,
		newFor: ui.NewRetirementFor, view: ui.AssetRetRetirements, title: i18n.AssetRetNav, current: ui.RetirementsPath, read: s.assetRetRetireRows})
}

// assetRetRetireRows reads a page of retirements.
func (s *Server) assetRetRetireRows(ctx context.Context, f assetRetFilter) (assetRetRows, any, error) {
	params := gen.ListAssetRetirementsParams{LegalEntityID: f.company, AssetID: f.asset, PageSize: gen.NewOptInt32(assetRetPageSize), OrderBy: assetRetOrder}
	f.paging(&params.Status, &params.PageToken)
	res, err := s.API.ListAssetRetirements(ctx, params)
	if page, ok := res.(*gen.AssetRetirementPage); ok {
		return assetRetRowsOf(page.Items, assetRetRetireRow, page.NextPageToken), res, err
	}
	return assetRetRows{}, res, err
}

// assetRetRetireRow is a retirement in the list.
func assetRetRetireRow(it gen.AssetRetirement) ui.AssetRetRow {
	share := assetRetShareOf(it.Full, it.SharePercent, it.ShareCost)
	proceeds := moneyOf(it.Proceeds)
	return ui.AssetRetRow{Path: ui.RetirementPath(it.ID.String()), Company: it.CompanyCode, Posted: it.PostingDate,
		Asset: assetRetAssetOf(it.AssetID, it.AssetNumber, it.AssetDescription), Kind: labelOf(assetRetRetireKinds, it.Kind),
		Status: labelOf(assetRetStatuses, it.Status), Share: &share, Proceeds: &proceeds}
}

// assetRetTransfers is the transfers' list.
func (s *Server) assetRetTransfers(w http.ResponseWriter, r *http.Request, p *person) {
	s.assetRetList(w, r, p, assetRetListing{op: "listAssetTransfers", list: ui.TransfersFor, newPath: ui.NewTransferPath,
		newFor: ui.NewTransferFor, view: ui.AssetRetTransfers, title: i18n.AssetRetNavTransfers, current: ui.TransfersPath, read: s.assetRetMoveRows})
}

// assetRetMoveRows reads a page of transfers.
func (s *Server) assetRetMoveRows(ctx context.Context, f assetRetFilter) (assetRetRows, any, error) {
	params := gen.ListAssetTransfersParams{LegalEntityID: f.company, AssetID: f.asset, PageSize: gen.NewOptInt32(assetRetPageSize), OrderBy: assetRetOrder}
	f.paging(&params.Status, &params.PageToken)
	res, err := s.API.ListAssetTransfers(ctx, params)
	if page, ok := res.(*gen.AssetTransferPage); ok {
		return assetRetRowsOf(page.Items, assetRetMoveRow, page.NextPageToken), res, err
	}
	return assetRetRows{}, res, err
}

// assetRetMoveRow is a transfer in the list: where it went, the
// receiver's number for an asset transfer, the new cost center's code
// (else the profit center's) for a center transfer; an asset transfer's
// share.
func assetRetMoveRow(it gen.AssetTransfer) ui.AssetRetRow {
	row := ui.AssetRetRow{Path: ui.TransferPath(it.ID.String()), Company: it.CompanyCode, Posted: it.PostingDate,
		Asset: assetRetAssetOf(it.AssetID, it.AssetNumber, it.AssetDescription), Kind: labelOf(assetRetMoveKinds, it.Kind),
		Status: labelOf(assetRetStatuses, it.Status), To: it.ToAssetNumber.Or("")}
	if to, ok := it.To.Get(); ok {
		row.To = to.CostCenterCode.Or(to.ProfitCenterCode.Or(""))
	}
	if it.Kind == "asset" {
		share := assetRetShareOf(it.Full.Or(false), it.SharePercent, it.ShareCost)
		row.Share = &share
	}
	return row
}
