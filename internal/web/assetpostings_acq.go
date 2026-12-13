package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The asset acquisitions (ADR-0057 §6, T57c, T57d): their list, an
// acquisition's page with its entries per ledger, and its reversal,
// which posts each entry back in its ledger and gives the amount back to
// the line it came from. The reversal is a danger with a reason; it sends
// the acquisition's ETag, so one changed since the page was read is
// refused, never reversed unseen.

// assetPostQuery is a list's filters as the API takes them, and whether
// one is not valid (the list is then not read).
type assetPostQuery struct {
	company, asset gen.OptUUID
	from, to       gen.OptDate
	invalid        bool
}

// assetPostFiltersOf are a list's filters from its address: the company,
// the asset, the posting dates and the status or kind.
func (s *Server) assetPostFiltersOf(ctx context.Context, m me, q url.Values) (ui.AssetPostFilters, assetPostQuery) {
	f := ui.AssetPostFilters{Companies: companyOptions(s.companies(ctx, m), q.Get(ui.FieldCompany)), From: q.Get(ui.FieldFrom), To: q.Get(ui.FieldTo),
		Asset: q.Get(ui.FieldAsset), Status: q.Get(ui.FieldStatus)}
	var aq assetPostQuery
	var companyOK, assetOK bool
	aq.company, companyOK = idParam(q.Get(ui.FieldCompany))
	aq.asset, assetOK = idParam(f.Asset)
	aq.from, f.FromErr = dateParam(f.From)
	aq.to, f.ToErr = dateParam(f.To)
	aq.invalid = !companyOK || !assetOK || f.FromErr != "" || f.ToErr != ""
	return f, aq
}

// assetPostTabs are a list's statuses (or kinds), every one first, each
// keeping the other filters and starting at the first page.
func assetPostTabs(list func(url.Values) string, q url.Values, values []string, known map[string]i18n.Key) []ui.StatusTab {
	tabs := make([]ui.StatusTab, 0, len(values))
	for _, v := range values {
		k := known[v]
		if v == "" {
			k = i18n.AssetPostAll
		}
		tabs = append(tabs, ui.StatusTab{Label: k, Path: list(with(q, ui.FieldStatus, v)), Current: q.Get(ui.FieldStatus) == v})
	}
	return tabs
}

// assetPostAcqList is the acquisitions' list: every acquisition of the
// companies the person may act in, or a company's or an asset's, the
// latest posted first, by status.
func (s *Server) assetPostAcqList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	l := ui.AssetPostAcqList{Tabs: assetPostTabs(ui.AcquisitionsFor, q, []string{"", "posted", "reversed"}, assetPostStatuses)}
	var aq assetPostQuery
	l.Filters, aq = s.assetPostFiltersOf(ctx, m, q)
	if m.may(permPostAssets) {
		l.Worklist = ui.ClearingItemsFor(url.Values{ui.FieldCompany: {q.Get(ui.FieldCompany)}})
	}
	status := http.StatusOK
	if aq.invalid {
		l.Invalid, status = true, http.StatusBadRequest
		s.render(w, r, status, ui.AssetPostAcquisitions(s.page(i18n.AssetPostNav, ui.AcquisitionsPath, p, m), l))
		return
	}
	params := gen.ListAssetAcquisitionsParams{LegalEntityID: aq.company, AssetID: aq.asset, PostingDateFrom: aq.from, PostingDateTo: aq.to,
		PageSize: gen.NewOptInt32(assetPostPageSize), OrderBy: gen.NewOptString("posting_date desc")}
	setString(&params.Status, l.Filters.Status)
	setString(&params.PageToken, q.Get(ui.FieldPage))
	res, err := s.API.ListAssetAcquisitions(ctx, params)
	if page, isPage := res.(*gen.AssetAcquisitionPage); isPage {
		l.Rows = assetPostAcqRows(page.Items)
		l.More = nextList(ui.AcquisitionsFor, q, page.NextPageToken)
	} else {
		prob, show := s.refusal(w, r, p, "listAssetAcquisitions", res, err)
		if !show {
			return
		}
		l.Refusal, status = explainIn(i18n.AssetPostProblems, i18n.AssetPostAcqRefusedTitle, prob, m), int(prob.Status)
	}
	s.render(w, r, status, ui.AssetPostAcquisitions(s.page(i18n.AssetPostNav, ui.AcquisitionsPath, p, m), l))
}

// assetPostAcqRows are acquisitions in a list, each by where it came
// from: its line's document, else its offset account.
func assetPostAcqRows(items []gen.AssetAcquisition) []ui.AssetPostAcqRow {
	out := make([]ui.AssetPostAcqRow, 0, len(items))
	for _, a := range items {
		row := ui.AssetPostAcqRow{Path: ui.AcquisitionPath(a.ID.String()), Company: a.CompanyCode, Asset: a.AssetNumber, AssetText: a.AssetDescription,
			Posted: a.PostingDate, Valued: a.ValueDate, Amount: moneyOf(a.Amount), Status: labelOf(assetPostStatuses, a.Status)}
		if src, ok := a.Source.Get(); ok {
			row.Origin = src.DocumentNumber
		} else if acc, ok := a.OffsetAccount.Get(); ok {
			row.Origin = acc.Number
		}
		out = append(out, row)
	}
	return out
}

// assetPostAcqDoc is an acquisition's page, with what was just done.
func (s *Server) assetPostAcqDoc(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showAssetPostAcq(w, r, p, m, id, http.StatusOK, ui.AssetPostAcqDoc{Done: assetPostDone[r.URL.Query().Get("done")]}, nil)
}

// showAssetPostAcq renders the acquisition with status: read again, with
// its ETag, and, for a person who may post while it is posted, the form
// that reverses it (rv as typed, or a fresh one).
func (s *Server) showAssetPostAcq(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, d ui.AssetPostAcqDoc,
	rv *ui.AssetPostReverseForm) {
	ctx := r.Context()
	res, err := s.API.GetAssetAcquisition(ctx, gen.GetAssetAcquisitionParams{ID: id})
	got, ok := res.(*gen.GetAssetAcquisitionOKHeaders)
	if !ok {
		s.assetPostRefused(w, r, p, m, "getAssetAcquisition", res, err, i18n.AssetPostAcqTitle, ui.AcquisitionsPath)
		return
	}
	a := got.Response
	d.ID, d.Asset = a.ID.String(), assetPostAssetOf(a.AssetID, a.AssetNumber, a.AssetDescription, a.CompanyCode)
	d.Posted, d.Valued, d.At, d.Year = a.PostingDate, a.ValueDate, a.CreatedAt, a.FiscalYear
	d.Amount, d.AmountLC, d.AmountGC = moneyOf(a.Amount), moneyOf(a.AmountLc), moneyOf(a.AmountGc)
	d.Status, d.Text, d.Entries = labelOf(assetPostStatuses, a.Status), a.Text.Or(""), assetPostEntries(m, a.Entries)
	d.Source, d.Offset = assetPostSourceOf(m, a)
	if rev, ok := a.Reversal.Get(); ok {
		d.ReversedOn, d.ReversalReason = &rev.PostingDate, rev.Reason
	}
	d.By = s.names(ctx, p, []uuid.UUID{a.CreatedBy})[a.CreatedBy]
	if m.may(permPostAssets) && a.Status == "posted" {
		if rv == nil {
			rv = &ui.AssetPostReverseForm{Key: uuid.NewString()}
		}
		rv.Action, rv.CSRF, rv.ETag = ui.AcquisitionReversePath(d.ID), p.CSRF, got.ETag.Or("")
		d.Reverse = rv
	}
	s.render(w, r, status, ui.AssetPostAcquisition(s.page(i18n.AssetPostAcqTitle, ui.AcquisitionsPath, p, m), d))
}

// assetPostSourceOf is where the acquisition came from: its clearing
// line, with the supplier invoice behind it, or its offset account.
func assetPostSourceOf(m me, a gen.AssetAcquisition) (*ui.AssetPostSource, string) {
	if src, ok := a.Source.Get(); ok {
		out := &ui.AssetPostSource{Entry: assetPostDoc(m, src.EntryID, src.DocumentNumber), Line: src.LineNo,
			Context: labelOf(assetPostContexts, src.SourceContext)}
		if inv, ok := src.SupplierInvoice.Get(); ok {
			out.Invoice, out.Reference, out.Supplier = inv.DocumentNumber, inv.SupplierReference, inv.SupplierName
		}
		return out, ""
	}
	if acc, ok := a.OffsetAccount.Get(); ok {
		return nil, acc.Number + " " + acc.Name
	}
	return nil, ""
}

// assetPostAcqReverse reverses the acquisition (reverseAssetAcquisition)
// with the reason and posting date typed: done, its page says so; a
// reason missing or a date that is not one is said on the form with its
// key kept; refused, the page says why and offers the reversal again
// with a fresh key and the acquisition's ETag read again.
func (s *Server) assetPostAcqReverse(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	back := ui.AcquisitionPath(id.String())
	ifMatch, key, ok := s.formFields(w, r, back, i18n.AssetPostAcqTitle)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	rv := &ui.AssetPostReverseForm{Key: key, Reason: strings.TrimSpace(r.PostForm.Get(ui.FieldAssetPostReason)),
		Date: strings.TrimSpace(r.PostForm.Get(ui.FieldPostingDate))}
	rv.ReasonErr = reasonError(rv.Reason, true)
	date, dateErr := dateParam(rv.Date)
	if dateErr != "" {
		rv.DateErr = i18n.AssetPostDateInvalid
	}
	if rv.ReasonErr != "" || rv.DateErr != "" {
		s.showAssetPostAcq(w, r, p, m, id, http.StatusUnprocessableEntity, ui.AssetPostAcqDoc{}, rv)
		return
	}
	res, err := s.API.ReverseAssetAcquisition(r.Context(), &gen.AssetAcquisitionReverse{Reason: rv.Reason, PostingDate: date},
		gen.ReverseAssetAcquisitionParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.ReverseAssetAcquisitionOKHeaders); ok {
		http.Redirect(w, r, back+"?done=reversed", http.StatusSeeOther)
		return
	}
	prob, show := s.refusal(w, r, p, "reverseAssetAcquisition", res, err)
	if !show {
		return
	}
	rv.Key = keptOrNew("")
	s.showAssetPostAcq(w, r, p, m, id, int(prob.Status),
		ui.AssetPostAcqDoc{Refusal: explainIn(i18n.AssetPostProblems, i18n.AssetPostReverseRefusedTitle, prob, m)}, rv)
}
