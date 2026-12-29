package web

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The worklist of acquisitions (ADR-0057 §6, T57c): the leading ledger's
// lines on a company's asset clearing accounts in a fiscal year, what
// acquisitions used of each and what is left, each with the way to the
// form that acquires from it. A reversed line with acquisitions offers
// its reversal's line to each asset holding them, for the most the API
// says it may take off again. The lines are ledger amounts: the API also
// asks for ledger.entry.read, and says so when it is missing.

// assetPostShowTabs are the worklist's views: the open lines first, then
// every line, each keeping the company and year.
func assetPostShowTabs(q url.Values) []ui.StatusTab {
	show := q.Get(ui.FieldAssetPostShow)
	return []ui.StatusTab{
		{Label: i18n.AssetPostShowOpen, Path: ui.ClearingItemsFor(with(q, ui.FieldAssetPostShow, "")), Current: show != ui.AssetPostShowAll},
		{Label: i18n.AssetPostShowAll, Path: ui.ClearingItemsFor(with(q, ui.FieldAssetPostShow, ui.AssetPostShowAll)), Current: show == ui.AssetPostShowAll},
	}
}

// assetPostClearing is the worklist of a company, the one the address
// names or the only one the person may act in, and a fiscal year, the
// company's year today unless one is named, chosen from the company's
// years.
func (s *Server) assetPostClearing(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	names := s.companies(ctx, m)
	company := datedCompany(q.Get(ui.FieldCompany), companyOptions(names, ""))
	l := ui.AssetPostClearingList{Tabs: assetPostShowTabs(q), Companies: companyOptions(names, company), Show: q.Get(ui.FieldAssetPostShow)}
	l.Years = s.fiscalYears(ctx, m, company, l.Companies)
	page := s.page(i18n.AssetPostNavClearing, ui.ClearingItemsPath, p, m)
	if company == "" {
		l.NoCompany = true
		s.render(w, r, http.StatusOK, ui.AssetPostClearing(page, l))
		return
	}
	if l.Year = q.Get(ui.FieldYear); l.Year == "" {
		l.Year = s.year(ctx, m, company)
	}
	le, err := uuid.Parse(company)
	year, yearErr := numberIn(l.Year, 1900, 2999, i18n.AssetPostYearInvalid)
	if l.YearErr = yearErr; err != nil {
		l.YearErr = i18n.FilterInvalid
	}
	if l.YearErr != "" {
		s.render(w, r, http.StatusBadRequest, ui.AssetPostClearing(page, l))
		return
	}
	params := gen.ListAssetClearingItemsParams{LegalEntityID: le, FiscalYear: year, Remaining: gen.NewOptBool(l.Show != ui.AssetPostShowAll),
		PageSize: gen.NewOptInt32(assetPostPageSize)}
	setString(&params.PageToken, q.Get(ui.FieldPage))
	res, err := s.API.ListAssetClearingItems(ctx, params)
	status := http.StatusOK
	if got, isPage := res.(*gen.AssetClearingItemPage); isPage {
		l.Rows = assetPostClearingRows(m, company, got.Items)
		l.More = nextList(ui.ClearingItemsFor, q, got.NextPageToken)
	} else {
		prob, show := s.refusal(w, r, p, "listAssetClearingItems", res, err)
		if !show {
			return
		}
		l.Refusal, status = explainIn(i18n.AssetPostProblems, i18n.AssetPostClearingRefusedTitle, prob, m), int(prob.Status)
	}
	s.render(w, r, status, ui.AssetPostClearing(page, l))
}

// assetPostLeft reports whether an amount the API wrote is other than
// zero: a line with something left to acquire.
func assetPostLeft(amount string) bool { return strings.Trim(amount, "-0.") != "" }

// assetPostClearingRows are a page of lines: each by its entry and line,
// where it came from, its amounts as the API wrote them, the assets it
// went onto, and, for a person who may post, the way to acquire what is
// left of it or what its reversal's line offers each asset.
func assetPostClearingRows(m me, company string, items []gen.AssetClearingItem) []ui.AssetPostClearingRow {
	post := m.may(permPostAssets)
	out := make([]ui.AssetPostClearingRow, 0, len(items))
	for _, it := range items {
		row := ui.AssetPostClearingRow{Posted: it.PostingDate, Entry: assetPostDoc(m, it.EntryID, it.DocumentNumber), Line: it.LineNo,
			Context: labelOf(assetPostContexts, it.SourceContext), Account: it.AccountNumber + " " + it.AccountName, Amount: moneyOf(it.Amount),
			Used: moneyOf(it.Used), Remaining: moneyOf(it.Remaining), Reversed: it.SourceReversed}
		if inv, ok := it.SupplierInvoice.Get(); ok {
			row.Origin = inv.SupplierName + " " + inv.SupplierReference
		}
		for _, a := range it.Acquisitions {
			row.Assets = append(row.Assets, ui.AssetPostDoc{Number: a.AssetNumber, Path: ui.AcquisitionPath(a.ID.String())})
		}
		if post && !it.SourceReversed && assetPostLeft(it.Remaining.Amount) {
			row.Acquire = ui.AssetPostAcquireFrom(ui.AssetPostSourceOf(it.EntryID.String(), it.LineNo), company, it.Amount.Currency, "")
		}
		if rv, ok := it.Reversal.Get(); ok && post {
			source := ui.AssetPostSourceOf(rv.EntryID.String(), rv.LineNo)
			for _, o := range rv.Offers {
				row.Offers = append(row.Offers, ui.AssetPostOffer{Asset: o.AssetNumber, Amount: moneyOf(o.Amount),
					Acquire: ui.AssetPostAcquireFrom(source, company, o.Amount.Currency, o.AssetID.String())})
			}
		}
		out = append(out, row)
	}
	return out
}
