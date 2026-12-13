package web

import (
	"context"
	"net/http"
	"net/url"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Asset retirements (sale or scrapping) and transfers (to other centers,
// or a share to another asset), each with its page and reversal (batch
// 122, lane assetretire; ADR-0057 §8, ADR-0085). They post to the
// ledger. This file is the lane's: its routes, its inventory and what
// its pages share; the lists are in assetretire_lists.go, the pages and
// their reversal in assetretire_docs.go, the forms in
// assetretire_forms.go and what they send in assetretire_send.go.
// routes.go and operations.go already call both and need no further
// change.
//
// Every post sends the form's own idempotency key, so a resubmit or a
// double click replays the first answer and never posts twice; a
// reversal sends the document's ETag as If-Match. A form the screen's own
// checks refuse keeps its key; one the API refuses is drawn with a fresh
// key, since the API replays its refusal under the key it was sent. The
// amounts are the API's decimal strings, shown as it wrote them, each in
// its own currency: local and group currency never in one column.

// assetRetireRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) assetRetireRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.RetirementsPath, s.signedIn(s.assetRetRetirements))
	route("GET "+ui.NewRetirementPath, s.signedIn(s.assetRetRetireNew))
	route("POST "+ui.NewRetirementPath, s.signedIn(s.csrf(s.assetRetRetireSend)))
	route("GET "+ui.RetirementsPath+"/{id}", s.signedIn(s.assetRetRetirement))
	route("POST "+ui.RetirementsPath+"/{id}/"+ui.AssetRetReverse, s.signedIn(s.csrf(s.assetRetRetireReverse)))
	route("GET "+ui.TransfersPath, s.signedIn(s.assetRetTransfers))
	route("GET "+ui.NewTransferPath, s.signedIn(s.assetRetMoveNew))
	route("POST "+ui.NewTransferPath, s.signedIn(s.csrf(s.assetRetMoveSend)))
	route("GET "+ui.TransfersPath+"/{id}", s.signedIn(s.assetRetTransfer))
	route("POST "+ui.TransfersPath+"/{id}/"+ui.AssetRetReverse, s.signedIn(s.csrf(s.assetRetMoveReverse)))
}

// The lane's reads, a page's at most six (ADR-0052 §10): the lists read
// a page of documents and the companies; a document's page reads the
// document and who posted it; a form reads the asset (its header, its
// company and currency) and the companies, looks an asset up by its
// number in the company chosen, and a transfer's form the company's cost
// and profit centers it suggests, looking a typed code up when sent.
var (
	opAssetRetAsset      = Operation{ID: "getAsset", HiddenBy: permReadAssets}
	opAssetRetFind       = Operation{ID: "listAssets", Lookup: true}
	opAssetRetRetireList = []Operation{opMe, {ID: "listAssetRetirements", HiddenBy: permReadAssets}, opCompanies}
	opAssetRetMoveList   = []Operation{opMe, {ID: "listAssetTransfers", HiddenBy: permReadAssets}, opCompanies}
	opAssetRetRetireDoc  = []Operation{opMe, {ID: "getAssetRetirement", HiddenBy: permReadAssets}, opNames}
	opAssetRetMoveDoc    = []Operation{opMe, {ID: "getAssetTransfer", HiddenBy: permReadAssets}, opNames}
	opAssetRetRetireForm = []Operation{opMe, opAssetRetAsset, opCompanies, opAssetRetFind}
	opAssetRetMoveForm   = []Operation{opMe, opAssetRetAsset, opCompanies, opAssetRetFind, {ID: "listCostCenters", Lookup: true},
		{ID: "listProfitCenters", Lookup: true}}
)

// assetRetWrite is one of the lane's writes: each posts to the ledger,
// needs assets.asset.post and is x-agent false.
func assetRetWrite(id string) Operation {
	return Operation{ID: id, HiddenBy: permPostAssets, HumanOnly: true}
}

// assetRetScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var assetRetScreens = map[string][]Operation{
	"GET /asset-retirements":               opAssetRetRetireList,
	"GET /asset-retirements/new":           opAssetRetRetireForm,
	"POST /asset-retirements/new":          append([]Operation{assetRetWrite("createAssetRetirement")}, opAssetRetRetireForm...),
	"GET /asset-retirements/{id}":          opAssetRetRetireDoc,
	"POST /asset-retirements/{id}/reverse": append([]Operation{assetRetWrite("reverseAssetRetirement")}, opAssetRetRetireDoc...),
	"GET /asset-transfers":                 opAssetRetMoveList,
	"GET /asset-transfers/new":             opAssetRetMoveForm,
	"POST /asset-transfers/new":            append([]Operation{assetRetWrite("createAssetTransfer")}, opAssetRetMoveForm...),
	"GET /asset-transfers/{id}":            opAssetRetMoveDoc,
	"POST /asset-transfers/{id}/reverse":   append([]Operation{assetRetWrite("reverseAssetTransfer")}, opAssetRetMoveDoc...),
}

// assetRetPageSize is how many documents a list's page shows.
const assetRetPageSize = 25

// The open enumerations the catalog names: the retirements' and the
// transfers' kinds, their statuses (one set for both), the parts of a
// transfer's entries, the assets' statuses a form's header shows, the
// lists' tabs (every status first) and the notices of what was just
// done.
var (
	assetRetRetireKinds = map[string]i18n.Key{"sale": i18n.AssetRetKindSale, "scrapping": i18n.AssetRetKindScrapping}
	assetRetMoveKinds   = map[string]i18n.Key{"center": i18n.AssetRetKindCenter, "asset": i18n.AssetRetKindAsset}
	assetRetStatuses    = map[string]i18n.Key{"posted": i18n.AssetRetStatusPosted, "reversed": i18n.AssetRetStatusReversed}
	assetRetParts       = map[string]i18n.Key{"main": i18n.AssetRetPartMain, "catch_up": i18n.AssetRetPartCatchUp}
	assetRetAssetStates = map[string]i18n.Key{"planned": i18n.AssetRetAssetPlanned, "active": i18n.AssetRetAssetActive,
		"retired": i18n.AssetRetAssetRetired, "cancelled": i18n.AssetRetAssetCancelled}
	assetRetTabs = []string{"", "posted", "reversed"}
	assetRetDone = map[string]i18n.Key{"posted": i18n.AssetRetDonePosted, "reversed": i18n.AssetRetDoneReversed}
)

// assetRetBack is what a page of the lane goes back to: its title, the
// title of a read's refusal, its list and the list's name.
type assetRetBack struct {
	title, refused i18n.Key
	list           string
	listText       i18n.Key
}

var (
	assetRetRetireBack = assetRetBack{i18n.AssetRetRetirementTitle, i18n.AssetRetReadRefused, ui.RetirementsPath, i18n.AssetRetNav}
	assetRetMoveBack   = assetRetBack{i18n.AssetRetTransferTitle, i18n.AssetRetReadRefused, ui.TransfersPath, i18n.AssetRetNavTransfers}
)

// assetRetReadRefused answers a read a page cannot do without that
// failed: not found, the API's refusal on a page of its own with the way
// back to the list, or its failure (apiFailed).
func (s *Server) assetRetReadRefused(w http.ResponseWriter, r *http.Request, p *person, m me, op string, res any, err error, b assetRetBack) {
	prob, show := s.refusal(w, r, p, op, res, err)
	if show && prob.Status == http.StatusNotFound {
		s.notFound(w, r)
		return
	}
	if show {
		s.render(w, r, int(prob.Status), ui.RefusalScreen(s.page(b.title, b.list, p, m), b.refused, b.list, b.listText,
			*explainIn(i18n.AssetRetProblems, b.refused, prob, m)))
	}
}

// assetRetAssetOf is the asset a document names, linked to its page.
func assetRetAssetOf(id uuid.UUID, number, description string) ui.AssetRetAsset {
	return ui.AssetRetAsset{Number: number, Description: description, Path: ui.FixedAssetPath(id.String())}
}

// assetRetShareOf is how much a document took: all of it, or the
// percentage or cost it was given.
func assetRetShareOf(full bool, percent gen.OptString, cost gen.OptMoney) ui.AssetRetShare {
	sh := ui.AssetRetShare{Full: full, Percent: percent.Or("")}
	if c, ok := cost.Get(); ok {
		m := moneyOf(c)
		sh.Cost = &m
	}
	return sh
}

// assetRetEntries are a document's journal entries by ledger, each with
// its reversal once reversed, linked for a person who may read entries.
func assetRetEntries(m me, entries []gen.AssetDocumentEntry) []ui.AssetRetEntry {
	out := make([]ui.AssetRetEntry, 0, len(entries))
	for _, e := range entries {
		row := ui.AssetRetEntry{Ledger: e.LedgerCode, Part: labelOf(assetRetParts, e.Part.Or("")), Number: e.DocumentNumber}
		if m.may(permReadEntries) {
			row.Path = entryPath(e.JournalEntryID)
		}
		if rv, ok := e.ReversalJournalEntryID.Get(); ok {
			row.Reversal = e.ReversalDocumentNumber.Or("")
			if m.may(permReadEntries) {
				row.ReversalPath = entryPath(rv)
			}
		}
		out = append(out, row)
	}
	return out
}

// assetRetStatusTabs are a list's statuses, each keeping its filters and
// starting at its first page.
func assetRetStatusTabs(q url.Values, list func(url.Values) string) []ui.StatusTab {
	tabs := make([]ui.StatusTab, 0, len(assetRetTabs))
	for _, st := range assetRetTabs {
		k := assetRetStatuses[st]
		if st == "" {
			k = i18n.AssetRetAll
		}
		tabs = append(tabs, ui.StatusTab{Label: k, Path: list(with(q, ui.FieldStatus, st)), Current: q.Get(ui.FieldStatus) == st})
	}
	return tabs
}

// assetRetAssetRead reads the asset a form is for; ok is false when the
// answer was written instead (not found, the API's refusal or failure).
func (s *Server) assetRetAssetRead(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, b assetRetBack) (gen.Asset, bool) {
	res, err := s.API.GetAsset(r.Context(), gen.GetAssetParams{ID: id})
	if got, ok := res.(*gen.GetAssetOKHeaders); ok {
		return got.Response, true
	}
	s.assetRetReadRefused(w, r, p, m, "getAsset", res, err, b)
	return gen.Asset{}, false
}

// assetRetFormAssetOf is the asset as a form's header shows it: its
// number, description, class and status, its centers, and its values in
// the leading ledger, whose currency is the company's, the one a form's
// amounts are typed in.
func assetRetFormAssetOf(m me, a gen.Asset) ui.AssetRetFormAsset {
	f := ui.AssetRetFormAsset{ID: a.ID.String(), Asset: assetRetAssetOf(a.ID, a.AssetNumber, a.Description), Company: a.CompanyCode,
		Class: a.ClassCode, Status: labelOf(assetRetAssetStates, a.Status), CostCenter: a.CostCenterCode.Or(""), ProfitCenter: a.ProfitCenterCode.Or("")}
	if id, ok := a.CostCenterID.Get(); ok {
		f.CostCenterPath = centerLink(m, id)
	}
	if len(a.Values) > 0 {
		v := a.Values[0]
		cost, book := moneyOf(v.Cost), moneyOf(v.NetBookValue)
		f.Ledger, f.Cost, f.NetBook, f.Currency = v.LedgerCode, &cost, &book, v.Cost.Currency
	}
	return f
}

// assetRetFindAsset looks an asset of the company up by its number: its
// id, or what to say when there is none or the lookup failed.
func (s *Server) assetRetFindAsset(ctx context.Context, company uuid.UUID, number string) (uuid.UUID, i18n.Key) {
	res, err := s.API.ListAssets(ctx, gen.ListAssetsParams{LegalEntityID: gen.NewOptUUID(company), AssetNumber: gen.NewOptString(number),
		PageSize: gen.NewOptInt32(1)})
	page, ok := res.(*gen.AssetPage)
	switch {
	case !ok:
		return uuid.Nil, s.lookupError(ctx, "asset", res, err)
	case len(page.Items) == 0:
		return uuid.Nil, i18n.AssetRetAssetUnknown
	}
	return page.Items[0].ID, ""
}
