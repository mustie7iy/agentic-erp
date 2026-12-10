package web

import (
	"net/http"
	"net/url"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Goods receipts: the list, a receipt and its reversal, the receipt and the return against a purchase order (batch 118, lane receipts; ADR-0052 §2, ADR-0085). This file is
// the lane's: its routes, its inventory and the list. A movement's page
// and its reversal are in goodsreceipts_doc.go, the receipt's and the
// return's form in goodsreceipts_form.go. routes.go and operations.go
// already call both and need no further change.

// goodsReceiptRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) goodsReceiptRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.GoodsReceiptsPath, s.signedIn(s.goodsReceiptList))
	route("GET "+ui.NewGoodsReceiptPath, s.signedIn(s.newGoodsReceipt))
	route("POST "+ui.NewGoodsReceiptPath, s.signedIn(s.csrf(s.postGoodsReceipt)))
	route("GET "+ui.ReturnGoodsReceiptPath, s.signedIn(s.newGoodsReturn))
	route("POST "+ui.ReturnGoodsReceiptPath, s.signedIn(s.csrf(s.postGoodsReturn)))
	route("GET "+ui.GoodsReceiptsPath+"/{id}", s.signedIn(s.goodsReceiptDoc))
	route("POST "+ui.GoodsReceiptsPath+"/{id}/"+ui.GoodsReceiptReverse, s.signedIn(s.csrf(s.reverseGoodsReceipt)))
}

// permPostReceipts is postGoodsReceipt's and reverseGoodsReceipt's
// x-permission: the forms are refused and the reversal hidden without it
// (advisory, ADR-0052 §7; the API decides).
const permPostReceipts = "procurement.receipt.post"

// The lane's reads, a page's at most six (ADR-0052 §10): the list names
// its companies; a movement's page names its company, who posted it and,
// when its items are one order's, that order's number; the forms read
// the order with its supplier and the company's date today.
var (
	opReadOrder     = Operation{ID: "getPurchaseOrder", HiddenBy: permReadOrders}
	opGoodsReceipts = []Operation{opMe, opCompanies, {ID: "listGoodsReceipts", HiddenBy: permReadReceipts}}
	opGoodsReceipt  = []Operation{opMe, {ID: "getGoodsReceipt", HiddenBy: permReadReceipts}, opReadOrder, opCompanies, opNames}
	opGoodsForm     = []Operation{opMe, opReadOrder, opToday}
)

// goodsReceiptScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var goodsReceiptScreens = map[string][]Operation{
	"GET /purchasing/receipts":         opGoodsReceipts,
	"GET /purchasing/receipts/new":     opGoodsForm,
	"POST /purchasing/receipts/new":    append([]Operation{{ID: "postGoodsReceipt", HiddenBy: permPostReceipts}}, opGoodsForm...),
	"GET /purchasing/receipts/return":  opGoodsForm,
	"POST /purchasing/receipts/return": append([]Operation{{ID: "postGoodsReceipt", HiddenBy: permPostReceipts}}, opGoodsForm...),
	"GET /purchasing/receipts/{id}":    opGoodsReceipt,
	"POST /purchasing/receipts/{id}/reverse": append([]Operation{{ID: "reverseGoodsReceipt", HiddenBy: permPostReceipts}},
		opGoodsReceipt...),
}

// goodsReceiptPageSize is how many movements a list page shows.
const goodsReceiptPageSize = 25

// goodsProblems are the lane's own messages, looked up before the
// catalog's general ones.
var goodsProblems = i18n.GRProblems

// movementTypes are the movement types the API names (an open
// enumeration), in the pages' words.
var movementTypes = map[string]i18n.Key{"101": i18n.GRMovementReceipt, "102": i18n.GRMovementReceiptReversal, "122": i18n.GRMovementReturn,
	"123": i18n.GRMovementReturnReversal}

// stockTypes are the stock types the API names (an open enumeration).
var stockTypes = map[string]i18n.Key{"unrestricted": i18n.GRStockUnrestricted, "quality_inspection": i18n.GRStockQuality, "blocked": i18n.GRStockBlocked}

// goodsReceiptPath is a movement's page.
func goodsReceiptPath(id uuid.UUID) string { return ui.GoodsReceiptPath(id.String()) }

// goodsReceiptParams are the API's filters the address asks for, the
// latest movement first; valid is false when the company or the order is
// no id. A date that is none is its filter's error.
func goodsReceiptParams(q url.Values, f *ui.GRFilters) (params gen.ListGoodsReceiptsParams, valid bool) {
	params = gen.ListGoodsReceiptsParams{PageSize: gen.NewOptInt32(goodsReceiptPageSize), OrderBy: gen.NewOptString("posting_date desc")}
	var company, order bool
	params.LegalEntityID, company = idParam(f.Company)
	params.PurchaseOrderID, order = idParam(f.Order)
	if f.Number != "" {
		params.DocumentNumber = gen.NewOptString(f.Number)
	}
	params.PostingDateFrom, f.FromError = dateParam(f.From)
	params.PostingDateTo, f.ToError = dateParam(f.To)
	if v := q.Get(ui.FieldPage); v != "" {
		params.PageToken = gen.NewOptString(v)
	}
	return params, company && order
}

// goodsReceiptList is the goods receipts' list: a company's, an order's
// or every movement the person may see, the latest first.
func (s *Server) goodsReceiptList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	companies := s.companies(ctx, m)
	l := ui.GRList{Companies: companyOptions(companies, q.Get(ui.FieldCompany)), AllOrders: ui.GoodsReceiptsFor(with(q, ui.GoodsReceiptOrder, "")),
		Filters: ui.GRFilters{Company: q.Get(ui.FieldCompany), Order: q.Get(ui.GoodsReceiptOrder), Number: q.Get(ui.FieldNumber),
			From: q.Get(ui.FieldFrom), To: q.Get(ui.FieldTo)}}
	status := http.StatusOK
	params, valid := goodsReceiptParams(q, &l.Filters)
	switch {
	case !valid:
		l.Invalid, status = true, http.StatusBadRequest
	case l.Filters.FromError != "" || l.Filters.ToError != "":
		status = http.StatusBadRequest
	default:
		res, err := s.API.ListGoodsReceipts(ctx, params)
		page, isPage := res.(*gen.GoodsReceiptPage)
		if !isPage {
			prob, show := s.refusal(w, r, p, "listGoodsReceipts", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(goodsProblems, i18n.GRRefusedTitle, prob, m), int(prob.Status)
			break
		}
		for _, g := range page.Items {
			l.Rows = append(l.Rows, ui.GRRow{Path: goodsReceiptPath(g.ID), Number: g.DocumentNumber, Movement: labelOf(movementTypes, g.MovementType),
				Reversal: g.ReversalOfID.Set, Posting: g.PostingDate, Company: companies[g.LegalEntityID], Reference: g.Reference.Or(""), Items: len(g.Items)})
		}
		l.More = nextList(ui.GoodsReceiptsFor, q, page.NextPageToken)
	}
	s.render(w, r, status, ui.GoodsReceipts(s.page(i18n.GRTitle, ui.GoodsReceiptsPath, p, m), l))
}
