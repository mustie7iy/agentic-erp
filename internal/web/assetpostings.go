package web

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Asset acquisitions, from a line of the asset clearing account or against
// an offset account, their reversal, the clearing items' worklist, and
// impairments (batch 122, lane assetpostings; ADR-0057 §6 and As built,
// impairment; ADR-0085). They post to the ledger. This file is the lane's:
// its routes, its inventory and what its pages share; the acquisitions'
// list and page are in assetpostings_acq.go, the form that posts one in
// assetpostings_new.go, the worklist in assetpostings_clearing.go, the
// impairments in assetpostings_imp.go. routes.go and operations.go
// already call both and need no further change.
//
// Every post sends the form's own idempotency key, so a resubmit or a
// double click replays the first answer and never posts twice: a form the
// screen's own checks refuse keeps its key (nothing was sent under it),
// one the API refuses is drawn with a fresh key, since the API keeps its
// refusal under the key it was sent (keptOrNew). An acquisition's
// reversal sends the acquisition's ETag as If-Match, an impairment the
// asset's: a document changed since the page was read is refused (412),
// never posted on values the person did not see.

// assetPostingRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) assetPostingRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.ClearingItemsPath, s.signedIn(s.assetPostClearing))
	route("GET "+ui.AcquisitionsPath, s.signedIn(s.assetPostAcqList))
	route("GET "+ui.NewAcquisitionPath, s.signedIn(s.assetPostAcqNew))
	route("POST "+ui.NewAcquisitionPath, s.signedIn(s.csrf(s.assetPostAcqCreate)))
	route("GET "+ui.AcquisitionsPath+"/{id}", s.signedIn(s.assetPostAcqDoc))
	route("POST "+ui.AcquisitionsPath+"/{id}/"+ui.AssetPostReverse, s.signedIn(s.csrf(s.assetPostAcqReverse)))
	route("GET "+ui.ImpairmentsPath, s.signedIn(s.assetPostImpList))
	route("GET "+ui.NewImpairmentPath, s.signedIn(s.assetPostImpNew))
	route("POST "+ui.NewImpairmentPath, s.signedIn(s.csrf(s.assetPostImpCreate)))
	route("GET "+ui.ImpairmentsPath+"/{id}", s.signedIn(s.assetPostImpDoc))
}

// The lane's reads, a page's at most six (ADR-0052 §10): a list reads its
// page and the companies (the worklist the company's year besides); an
// acquisition's or an impairment's page reads it and who posted it; the
// acquisition's form reads the companies, the asset chosen and the
// company's accounts to suggest as offset, and, sent, looks the asset up
// by its number and the offset account by its own (lookups, part of the
// write); the impairment's form reads the asset, with its ETag, and the
// ledgers. The forms and the worklist read their fields' pick lists
// besides (opPickList), by which a form finds what was picked.
var (
	opAssetPostAsset   = Operation{ID: "getAsset", HiddenBy: permReadAssets}
	opAssetPostAcq     = []Operation{opMe, {ID: "getAssetAcquisition", HiddenBy: permReadAssets}, opNames}
	opAssetPostAcqForm = []Operation{opMe, opCompanies, opAssetPostAsset, opAccounts, {ID: "listAssets", HiddenBy: permReadAssets, Lookup: true},
		opPickList}
	opAssetPostImpForm = []Operation{opMe, opAssetPostAsset, opLedgers, opPickList}
)

// assetPostWrite is one of the lane's writes: each posts, x-agent false.
func assetPostWrite(id string) Operation {
	return Operation{ID: id, HiddenBy: permPostAssets, HumanOnly: true}
}

// assetPostScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var assetPostScreens = map[string][]Operation{
	"GET /asset-clearing-items":             {opMe, {ID: "listAssetClearingItems", HiddenBy: permReadAssets}, opCompanies, opToday, opPickList},
	"GET /asset-acquisitions":               {opMe, {ID: "listAssetAcquisitions", HiddenBy: permReadAssets}, opCompanies},
	"GET /asset-acquisitions/new":           opAssetPostAcqForm,
	"POST /asset-acquisitions/new":          append([]Operation{assetPostWrite("createAssetAcquisition")}, opAssetPostAcqForm...),
	"GET /asset-acquisitions/{id}":          opAssetPostAcq,
	"POST /asset-acquisitions/{id}/reverse": append([]Operation{assetPostWrite("reverseAssetAcquisition")}, opAssetPostAcq...),
	"GET /asset-impairments":                {opMe, {ID: "listAssetImpairments", HiddenBy: permReadAssets}, opCompanies},
	"GET /asset-impairments/new":            opAssetPostImpForm,
	"POST /asset-impairments/new":           append([]Operation{assetPostWrite("impairAsset")}, opAssetPostImpForm...),
	"GET /asset-impairments/{id}":           {opMe, {ID: "getAssetImpairment", HiddenBy: permReadAssets}, opNames},
}

// assetPostPageSize is how many acquisitions, lines or impairments a page
// shows.
const assetPostPageSize = 25

// The open enumerations the catalog names: the acquisitions' statuses,
// the impairments' kinds, the contexts a clearing line was posted by;
// the notices of what was just done.
var (
	assetPostStatuses = map[string]i18n.Key{"posted": i18n.AssetPostStatusPosted, "reversed": i18n.AssetPostStatusReversed}
	assetPostKinds    = map[string]i18n.Key{"loss": i18n.AssetPostKindLoss, "reversal": i18n.AssetPostKindReversal}
	assetPostContexts = map[string]i18n.Key{"payables": i18n.AssetPostContextPayables, "procurement": i18n.AssetPostContextProcurement,
		"ledger": i18n.AssetPostContextLedger}
	assetPostDone = map[string]i18n.Key{"posted": i18n.AssetPostDonePosted, "reversed": i18n.AssetPostDoneReversed,
		"impaired": i18n.AssetPostDoneImpaired}
)

// assetPostSource is a clearing line as the form's address names it
// (ui.AssetPostSourceOf): its leading-ledger entry and line number; ok is
// false when it names none.
func assetPostSource(v string) (gen.AssetAcquisitionSourceRef, bool) {
	entry, line, found := strings.Cut(v, ":")
	id, err := uuid.Parse(entry)
	n, nerr := strconv.ParseInt(line, 10, 32)
	if !found || err != nil || nerr != nil || n < 1 {
		return gen.AssetAcquisitionSourceRef{}, false
	}
	return gen.AssetAcquisitionSourceRef{EntryID: id, LineNo: int32(n)}, true
}

// assetPostDoc is a journal entry by its number, linked to its page for a
// person who may read entries.
func assetPostDoc(m me, id uuid.UUID, number string) ui.AssetPostDoc {
	d := ui.AssetPostDoc{Number: number}
	if m.may(permReadEntries) {
		d.Path = entryPath(id)
	}
	return d
}

// assetPostEntries are a posting's entries per ledger, with their
// reversals once reversed.
func assetPostEntries(m me, entries []gen.AssetDocumentEntry) []ui.AssetPostEntry {
	out := make([]ui.AssetPostEntry, 0, len(entries))
	for _, e := range entries {
		row := ui.AssetPostEntry{Ledger: e.LedgerCode, Entry: assetPostDoc(m, e.JournalEntryID, e.DocumentNumber)}
		if id, ok := e.ReversalJournalEntryID.Get(); ok {
			rv := assetPostDoc(m, id, e.ReversalDocumentNumber.Or(""))
			row.Reversal = &rv
		}
		out = append(out, row)
	}
	return out
}

// assetPostAssetOf is an asset as the lane's pages head it, linked to its
// page.
func assetPostAssetOf(id uuid.UUID, number, description, company string) ui.AssetPostAsset {
	return ui.AssetPostAsset{ID: id.String(), Number: number, Description: description, Company: company, Path: ui.FixedAssetPath(id.String())}
}

// assetPostRefused answers a document's read that failed: not found, or
// the API's refusal on a page of its own with the way back to the list,
// or its failure.
func (s *Server) assetPostRefused(w http.ResponseWriter, r *http.Request, p *person, m me, op string, res any, err error, title i18n.Key,
	list string) {
	prob, show := s.refusal(w, r, p, op, res, err)
	switch {
	case !show:
	case prob.Status == http.StatusNotFound:
		s.notFound(w, r)
	default:
		s.render(w, r, int(prob.Status), ui.RefusalScreen(s.page(title, ui.AcquisitionsPath, p, m), title, list, i18n.AssetPostBack,
			*explainIn(i18n.AssetPostProblems, title, prob, m)))
	}
}

// assetPostBarred answers a person who may not post with the form's page
// saying so and no form; it reports whether it did. Nothing but the
// person is read.
func (s *Server) assetPostBarred(w http.ResponseWriter, r *http.Request, p *person, m me, impairment bool) bool {
	if m.may(permPostAssets) {
		return false
	}
	if impairment {
		s.render(w, r, http.StatusForbidden, ui.AssetPostImpFormPage(s.page(i18n.AssetPostImpFormTitle, ui.AcquisitionsPath, p, m),
			ui.AssetPostImpForm{Barred: true}))
		return true
	}
	s.render(w, r, http.StatusForbidden, ui.AssetPostAcqFormPage(s.page(i18n.AssetPostAcqFormTitle, ui.AcquisitionsPath, p, m),
		ui.AssetPostAcqForm{Barred: true}))
	return true
}

// assetPostTyped are a posted form's fields by name, trimmed.
func assetPostTyped(r *http.Request, names ...string) map[string]string {
	out := make(map[string]string, len(names))
	for _, n := range names {
		out[n] = strings.TrimSpace(r.PostForm.Get(n))
	}
	return out
}
