package web

import (
	"context"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The form that posts an acquisition (createAssetAcquisition, ADR-0057
// §6, T57c, T57d): from a line of the asset clearing account, which the
// worklist links to with its company and currency, onto an asset chosen
// on its page or typed by its number, for an amount or all that is left;
// or, from an asset's page, onto that asset against an offset account
// typed by its number, for an amount in any currency. It posts to every
// ledger the company keeps, so its button is a danger. The form's key
// makes the post once-only: sent again, the API replays the first answer.

// assetPostAcqAbout is what the form is about, from its address or its
// hidden fields: the clearing line, and the asset chosen with its
// company.
type assetPostAcqAbout struct {
	source string
	ref    gen.AssetAcquisitionSourceRef
	asset  *gen.Asset
}

// assetPostAcqRead reads what the form is about; ok is false when the
// answer was written instead (no line nor asset named, one that is not
// one, or the asset's read refused or failed).
func (s *Server) assetPostAcqRead(w http.ResponseWriter, r *http.Request, p *person, m me, source, asset string) (assetPostAcqAbout, bool) {
	about := assetPostAcqAbout{source: source}
	var ok bool
	if source != "" {
		if about.ref, ok = assetPostSource(source); !ok {
			s.notFound(w, r)
			return about, false
		}
	}
	if asset == "" {
		if source == "" {
			s.notFound(w, r)
		}
		return about, source != ""
	}
	id, err := uuid.Parse(asset)
	if err != nil {
		s.notFound(w, r)
		return about, false
	}
	res, err := s.API.GetAsset(r.Context(), gen.GetAssetParams{ID: id})
	got, ok := res.(*gen.GetAssetOKHeaders)
	if !ok {
		s.assetPostRefused(w, r, p, m, "getAsset", res, err, i18n.AssetPostAcqFormTitle, ui.AcquisitionsPath)
		return about, false
	}
	about.asset = &got.Response
	return about, true
}

// assetPostAcqNew is the form, empty but for the company and currency
// the worklist names. Without a line or an asset it leads to the
// worklist, where every acquisition from a line starts.
func (s *Server) assetPostAcqNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok || s.assetPostBarred(w, r, p, m, false) {
		return
	}
	q := r.URL.Query()
	if q.Get(ui.FieldSource) == "" && q.Get(ui.FieldAsset) == "" {
		http.Redirect(w, r, ui.ClearingItemsPath, http.StatusSeeOther)
		return
	}
	about, ok := s.assetPostAcqRead(w, r, p, m, q.Get(ui.FieldSource), q.Get(ui.FieldAsset))
	if !ok {
		return
	}
	f := ui.AssetPostAcqForm{Key: uuid.NewString(), Values: map[string]string{ui.FieldCompany: q.Get(ui.FieldCompany),
		ui.FieldCurrency: q.Get(ui.FieldCurrency)}}
	s.renderAssetPostAcq(w, r, p, m, http.StatusOK, about, f)
}

// renderAssetPostAcq renders the form with status: the line and the
// asset it is about, the companies to pick an asset in, the fields' pick
// lists (the company's assets and the asset's company's accounts
// searched, the currencies read), and, against an offset account, the
// asset's local currency where none is chosen and the company's accounts
// suggested to a person who may not read their list.
func (s *Server) renderAssetPostAcq(w http.ResponseWriter, r *http.Request, p *person, m me, status int, about assetPostAcqAbout,
	f ui.AssetPostAcqForm) {
	ctx := r.Context()
	f.CSRF, f.Source = p.CSRF, about.source
	if about.source != "" {
		f.SourceLine = about.ref.LineNo
		f.SourcePath = assetPostDoc(m, about.ref.EntryID, "").Path
	}
	f.Picks = ui.AssetPostPicks{Assets: s.lookupOf(m, ui.LookupFixedAsset), Accounts: s.lookupOf(m, ui.LookupAccount),
		Currencies: s.lookupList(ctx, m, ui.LookupCurrency, uuid.Nil)}
	if a := about.asset; a != nil {
		asset := assetPostAssetOf(a.ID, a.AssetNumber, a.Description, a.CompanyCode)
		f.Asset, f.Picks.Company = &asset, a.LegalEntityID.String()
		if f.Values[ui.FieldCurrency] == "" && len(a.Values) > 0 {
			f.Values[ui.FieldCurrency] = a.Values[0].Cost.Currency
		}
		if about.source == "" && !searches(f.Picks.Accounts) {
			f.Accounts = s.chartOf(ctx, m, a.LegalEntityID).options()
		}
	} else {
		f.Companies = companyOptions(s.companies(ctx, m), f.Values[ui.FieldCompany])
	}
	s.render(w, r, status, ui.AssetPostAcqFormPage(s.page(i18n.AssetPostAcqFormTitle, ui.AcquisitionsPath, p, m), f))
}

// assetPostAcqCreate posts the acquisition: posted, its page says so; a
// field missing or not valid, or a number no asset or account has, is
// said beside it with the form's key kept, nothing sent; refused, the
// form says why with what was typed and a fresh key.
func (s *Server) assetPostAcqCreate(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.ClearingItemsPath, i18n.AssetPostNavClearing)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok || s.assetPostBarred(w, r, p, m, false) {
		return
	}
	about, ok := s.assetPostAcqRead(w, r, p, m, r.PostForm.Get(ui.FieldSource), r.PostForm.Get(ui.FieldAsset))
	if !ok {
		return
	}
	ctx := r.Context()
	f := ui.AssetPostAcqForm{Key: key, Errors: map[string]ui.FormSaid{}, Values: assetPostTyped(r, ui.FieldCompany, ui.FieldAssetPostNumber,
		ui.FieldAssetPostOffset, ui.FieldAssetPostAmount, ui.FieldCurrency, ui.FieldAssetPostValueDate, ui.FieldPostingDate, ui.FieldAssetPostText)}
	body := s.assetPostAcqBody(ctx, m, about, f)
	if len(f.Errors) > 0 {
		s.renderAssetPostAcq(w, r, p, m, http.StatusUnprocessableEntity, about, f)
		return
	}
	res, err := s.API.CreateAssetAcquisition(ctx, body, gen.CreateAssetAcquisitionParams{IdempotencyKey: key})
	if got, ok := res.(*gen.AssetAcquisitionHeaders); ok {
		http.Redirect(w, r, ui.AcquisitionPath(got.Response.ID.String())+"?done=posted", http.StatusSeeOther) // #nosec G710 -- a fixed path and a UUID
		return
	}
	prob, show := s.refusal(w, r, p, "createAssetAcquisition", res, err)
	if !show {
		return
	}
	f.Refusal, f.Key = explainIn(i18n.AssetPostProblems, i18n.AssetPostAcqRefusedTitle, prob, m), keptOrNew("")
	s.renderAssetPostAcq(w, r, p, m, int(prob.Status), about, f)
}

// assetPostAcqBody is the acquisition the form typed, with what is wrong
// with each field in f.Errors: from the line, or against the offset
// account; the asset picked by its number and the account by its own
// found in the company's pick lists (pickedEntry's rule), or looked up
// as typed for a person who may not read them.
func (s *Server) assetPostAcqBody(ctx context.Context, m me, about assetPostAcqAbout, f ui.AssetPostAcqForm) *gen.AssetAcquisitionCreate {
	loc, _ := i18n.From(ctx) // every request has its locale (localized)
	v, fail := f.Values, func(field string, k i18n.Key) { f.Errors[field] = ui.FormSaid{Key: k} }
	body := &gen.AssetAcquisitionCreate{}
	var company uuid.UUID
	if about.asset != nil {
		body.AssetID, company = about.asset.ID, about.asset.LegalEntityID
	} else {
		body.AssetID, company = s.assetPostAssetTyped(ctx, m, v[ui.FieldCompany], v[ui.FieldAssetPostNumber], fail)
	}
	if about.source != "" {
		body.Source = gen.NewOptAssetAcquisitionSourceRef(about.ref)
	} else if id, ok := s.assetPostOffsetTyped(ctx, m, company, v[ui.FieldAssetPostOffset], fail); ok {
		body.OffsetAccountID = gen.NewOptUUID(id)
	}
	if v[ui.FieldAssetPostAmount] != "" || about.source == "" {
		amount, err := amountTyped(loc, v[ui.FieldAssetPostAmount])
		currency := strings.ToUpper(v[ui.FieldCurrency])
		switch {
		case err != "":
			fail(ui.FieldAssetPostAmount, err)
		case currency == "":
			fail(ui.FieldCurrency, i18n.AssetPostCurrencyNeeded)
		default:
			body.Amount = gen.NewOptMoney(gen.Money{Amount: amount, Currency: currency})
		}
	}
	body.ValueDate = assetPostDate(v, ui.FieldAssetPostValueDate, fail)
	body.PostingDate = assetPostDate(v, ui.FieldPostingDate, fail)
	body.Text = assetPostText(v[ui.FieldAssetPostText], fail)
	return body
}

// assetPostDate is a form's optional date, or what is wrong with it.
func assetPostDate(v map[string]string, field string, fail func(string, i18n.Key)) gen.OptDate {
	d, err := dateParam(v[field])
	if err != "" {
		fail(field, i18n.AssetPostDateInvalid)
	}
	return d
}

// assetPostText is a posting's optional text, at most the API's 200
// characters.
func assetPostText(text string, fail func(string, i18n.Key)) gen.OptString {
	if err := textError(text, 200); err != "" {
		fail(ui.FieldAssetPostText, err)
	}
	var out gen.OptString
	setString(&out, text)
	return out
}

// assetPostAssetTyped is the asset picked by its number in the company
// chosen (pickedAsset: the company's pick list, else listAssets, a
// lookup), with its company; what is wrong is said on the field.
func (s *Server) assetPostAssetTyped(ctx context.Context, m me, company, number string, fail func(string, i18n.Key)) (uuid.UUID, uuid.UUID) {
	le, err := uuid.Parse(company)
	switch {
	case err != nil:
		fail(ui.FieldCompany, i18n.AssetPostCompanyNeeded)
		return uuid.Nil, uuid.Nil
	case number == "":
		fail(ui.FieldAssetPostNumber, i18n.AssetPostAssetNeeded)
		return uuid.Nil, le
	}
	id, wrong := s.pickedAsset(ctx, m, le, number, i18n.AssetPostAssetUnknown, false)
	if wrong != "" {
		fail(ui.FieldAssetPostNumber, wrong)
	}
	return id, le
}

// assetPostOffsetTyped is the offset account picked by its number in the
// asset's company (pickedOr: the company's pick list, else listAccounts,
// a lookup); ok is false, what is wrong said on the field, when it names
// none.
func (s *Server) assetPostOffsetTyped(ctx context.Context, m me, company uuid.UUID, number string, fail func(string, i18n.Key)) (uuid.UUID, bool) {
	if number == "" {
		fail(ui.FieldAssetPostOffset, i18n.AssetPostOffsetNeeded)
		return uuid.Nil, false
	}
	id, known, err := s.pickedOr(ctx, m, ui.LookupAccount, company, s.accountFinder(ctx, company))(number)
	switch {
	case err != "":
		fail(ui.FieldAssetPostOffset, err)
	case !known:
		fail(ui.FieldAssetPostOffset, i18n.AssetPostOffsetUnknown)
	default:
		return id, true
	}
	return uuid.Nil, false
}
