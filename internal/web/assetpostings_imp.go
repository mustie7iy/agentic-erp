package web

import (
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Impairments (ADR-0057 As built, impairment; IAS 36): their list, an
// impairment's page, and the form that posts an impairment loss on an
// asset, or the reversal of earlier ones, in one ledger, from the asset's
// page. The amount is the person's, measured outside the system, in the
// company's local currency. The form sends the asset's ETag, so an asset
// changed since the form was read is refused, never impaired unseen, and
// its own key, so a resubmit posts once. An impairment is never changed
// nor reversed as a document: a loss is reversed by posting a reversal.

// assetPostImpList is the impairments' list: every impairment of the
// companies the person may act in, or a company's or an asset's, the
// latest posted first, by kind.
func (s *Server) assetPostImpList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	l := ui.AssetPostImpList{Tabs: statusTabsOf(ui.ImpairmentsFor, q, []string{"", "loss", "reversal"}, assetPostKinds, i18n.AssetPostAll)}
	var aq assetPostQuery
	l.Filters, aq = s.assetPostFiltersOf(ctx, m, q)
	status := http.StatusOK
	if aq.invalid {
		l.Invalid, status = true, http.StatusBadRequest
		s.render(w, r, status, ui.AssetPostImpairments(s.page(i18n.AssetPostImpNav, ui.AcquisitionsPath, p, m), l))
		return
	}
	params := gen.ListAssetImpairmentsParams{LegalEntityID: aq.company, AssetID: aq.asset, PostingDateFrom: aq.from, PostingDateTo: aq.to,
		PageSize: gen.NewOptInt32(assetPostPageSize), OrderBy: gen.NewOptString("posting_date desc")}
	setString(&params.Kind, l.Filters.Status)
	setString(&params.PageToken, q.Get(ui.FieldPage))
	res, err := s.API.ListAssetImpairments(ctx, params)
	if page, isPage := res.(*gen.AssetImpairmentPage); isPage {
		for _, it := range page.Items {
			l.Rows = append(l.Rows, ui.AssetPostImpRow{Path: ui.ImpairmentPath(it.ID.String()), Company: it.CompanyCode, Asset: it.AssetNumber,
				AssetText: it.AssetDescription, Ledger: it.LedgerCode, Posted: it.PostingDate, Kind: labelOf(assetPostKinds, it.Kind),
				Amount: moneyOf(it.Amount), Before: moneyOf(it.CarryingAmount), After: moneyOf(it.CarryingAmountAfter)})
		}
		l.More = nextList(ui.ImpairmentsFor, q, page.NextPageToken)
	} else {
		prob, show := s.refusal(w, r, p, "listAssetImpairments", res, err)
		if !show {
			return
		}
		l.Refusal, status = explainIn(i18n.AssetPostProblems, i18n.AssetPostImpRefusedTitle, prob, m), int(prob.Status)
	}
	s.render(w, r, status, ui.AssetPostImpairments(s.page(i18n.AssetPostImpNav, ui.AcquisitionsPath, p, m), l))
}

// assetPostImpDoc is an impairment's page, with what was just done.
func (s *Server) assetPostImpDoc(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx := r.Context()
	res, err := s.API.GetAssetImpairment(ctx, gen.GetAssetImpairmentParams{ID: id})
	it, ok := res.(*gen.AssetImpairment)
	if !ok {
		s.assetPostRefused(w, r, p, m, "getAssetImpairment", res, err, i18n.AssetPostImpTitle, ui.ImpairmentsPath)
		return
	}
	d := ui.AssetPostImpDoc{Asset: assetPostAssetOf(it.AssetID, it.AssetNumber, it.AssetDescription, it.CompanyCode), Ledger: it.LedgerCode + " " + it.LedgerName,
		Text: it.Text.Or(""), Kind: labelOf(assetPostKinds, it.Kind), Posted: it.PostingDate, Valued: it.ValueDate, At: it.CreatedAt,
		Year: it.FiscalYear, Period: it.Period, Amount: moneyOf(it.Amount), AmountGC: moneyOf(it.AmountGc), Before: moneyOf(it.CarryingAmount),
		After: moneyOf(it.CarryingAmountAfter), Unimpaired: moneyOf(it.UnimpairedAmount), Entries: assetPostEntries(m, it.Entries),
		By: s.names(ctx, p, []uuid.UUID{it.CreatedBy})[it.CreatedBy], Done: assetPostDone[r.URL.Query().Get("done")]}
	s.render(w, r, http.StatusOK, ui.AssetPostImpairment(s.page(i18n.AssetPostImpTitle, ui.AcquisitionsPath, p, m), d))
}

// assetPostImpNew is the form for the asset in the address: a loss in
// the leading ledger, in the company's local currency. Without an asset
// it leads to the fixed assets, where an impairment starts.
func (s *Server) assetPostImpNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok || s.assetPostBarred(w, r, p, m, true) {
		return
	}
	if r.URL.Query().Get(ui.FieldAsset) == "" {
		http.Redirect(w, r, ui.FixedAssetsPath, http.StatusSeeOther)
		return
	}
	s.renderAssetPostImp(w, r, p, m, http.StatusOK, ui.AssetPostImpForm{Key: uuid.NewString(), Values: map[string]string{ui.FieldAssetPostKind: "loss"}})
}

// renderAssetPostImp renders the form with status for the asset in the
// address, read with its ETag; a form without an ETag takes the asset's
// as read, and one without a currency the asset's local currency.
func (s *Server) renderAssetPostImp(w http.ResponseWriter, r *http.Request, p *person, m me, status int, f ui.AssetPostImpForm) {
	id, err := uuid.Parse(r.URL.Query().Get(ui.FieldAsset))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ctx := r.Context()
	res, err := s.API.GetAsset(ctx, gen.GetAssetParams{ID: id})
	got, ok := res.(*gen.GetAssetOKHeaders)
	if !ok {
		s.assetPostRefused(w, r, p, m, "getAsset", res, err, i18n.AssetPostImpFormTitle, ui.FixedAssetsPath)
		return
	}
	a := got.Response
	f.Currencies = s.lookupList(ctx, m, ui.LookupCurrency, uuid.Nil)
	f.CSRF, f.Asset = p.CSRF, assetPostAssetOf(a.ID, a.AssetNumber, a.Description, a.CompanyCode)
	if f.ETag == "" {
		f.ETag = got.ETag.Or("")
	}
	if f.Values[ui.FieldCurrency] == "" && len(a.Values) > 0 {
		f.Values[ui.FieldCurrency] = a.Values[0].Cost.Currency
	}
	f.Ledgers = ledgerOptions(s.ledgers(ctx, m), f.Values[ui.FieldLedger])
	s.render(w, r, status, ui.AssetPostImpFormPage(s.page(i18n.AssetPostImpFormTitle, ui.AcquisitionsPath, p, m), f))
}

// assetPostImpCreate posts the impairment (impairAsset): posted, its page
// says so; a field missing or not valid is said beside it with the
// form's key and ETag kept, nothing sent; refused, the form says why
// with what was typed, a fresh key and the asset's ETag read again.
func (s *Server) assetPostImpCreate(w http.ResponseWriter, r *http.Request, p *person) {
	asset, err := uuid.Parse(r.URL.Query().Get(ui.FieldAsset))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, ui.NewImpairmentFor(asset.String()), i18n.AssetPostImpFormTitle)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok || s.assetPostBarred(w, r, p, m, true) {
		return
	}
	f := ui.AssetPostImpForm{ETag: ifMatch, Key: key, Errors: map[string]ui.FormSaid{}, Values: assetPostTyped(r, ui.FieldAssetPostKind, ui.FieldLedger,
		ui.FieldAssetPostAmount, ui.FieldCurrency, ui.FieldAssetPostValueDate, ui.FieldPostingDate, ui.FieldAssetPostText)}
	body := assetPostImpBody(r, f)
	if len(f.Errors) > 0 {
		s.renderAssetPostImp(w, r, p, m, http.StatusUnprocessableEntity, f)
		return
	}
	res, err := s.API.ImpairAsset(r.Context(), body, gen.ImpairAssetParams{ID: asset, IfMatch: ifMatch, IdempotencyKey: key})
	if got, ok := res.(*gen.AssetImpairmentHeaders); ok {
		http.Redirect(w, r, ui.ImpairmentPath(got.Response.ID.String())+"?done=impaired", http.StatusSeeOther)
		return
	}
	prob, show := s.refusal(w, r, p, "impairAsset", res, err)
	if !show {
		return
	}
	f.Refusal, f.Key, f.ETag = explainIn(i18n.AssetPostProblems, i18n.AssetPostImpRefusedTitle, prob, m), keptOrNew(""), ""
	s.renderAssetPostImp(w, r, p, m, int(prob.Status), f)
}

// assetPostImpBody is the impairment the form typed, with what is wrong
// with each field in f.Errors.
func assetPostImpBody(r *http.Request, f ui.AssetPostImpForm) *gen.AssetImpairmentCreate {
	loc, _ := i18n.From(r.Context()) // every request has its locale (localized)
	v, fail := f.Values, func(field string, k i18n.Key) { f.Errors[field] = ui.FormSaid{Key: k} }
	body := &gen.AssetImpairmentCreate{Kind: v[ui.FieldAssetPostKind]}
	if body.Kind == "" {
		fail(ui.FieldAssetPostKind, i18n.AssetPostKindNeeded)
	}
	var ok bool
	if body.LedgerID, ok = idParam(v[ui.FieldLedger]); !ok {
		fail(ui.FieldLedger, i18n.FilterInvalid)
	}
	amount, err := amountTyped(loc, v[ui.FieldAssetPostAmount])
	if err != "" {
		fail(ui.FieldAssetPostAmount, err)
	}
	if body.Amount = (gen.Money{Amount: amount, Currency: strings.ToUpper(v[ui.FieldCurrency])}); body.Amount.Currency == "" {
		fail(ui.FieldCurrency, i18n.AssetPostCurrencyNeeded)
	}
	body.ValueDate = assetPostDate(v, ui.FieldAssetPostValueDate, fail)
	body.PostingDate = assetPostDate(v, ui.FieldPostingDate, fail)
	body.Text = assetPostText(v[ui.FieldAssetPostText], fail)
	return body
}
