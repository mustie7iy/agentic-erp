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

// The forms that retire and transfer an asset (ADR-0057 §8): each is an
// asset's, by its id in ui.FieldAsset, as the asset's page links to it;
// without one it asks for the company and the asset's number first and
// leads to the asset's form. A person who may not post is answered 403
// with no form and nothing more read. Sending one posts at once, one
// entry or two per ledger: its button is a danger and says so. What it
// sends is built in assetretire_send.go.

// assetRetForm is one of the two forms: whether it transfers, its
// addresses, its operation, its title, the nav row it belongs to, what
// it goes back to, its kind when fresh, and what it sends.
type assetRetForm struct {
	transfer bool
	path     string
	newFor   func(string) string
	op       string
	title    i18n.Key
	current  string
	back     assetRetBack
	kind     string
}

var (
	assetRetRetireForm = assetRetForm{path: ui.NewRetirementPath, newFor: ui.NewRetirementFor, op: "createAssetRetirement",
		title: i18n.AssetRetRetireTitle, current: ui.RetirementsPath, back: assetRetRetireBack, kind: "sale"}
	assetRetMoveForm = assetRetForm{transfer: true, path: ui.NewTransferPath, newFor: ui.NewTransferFor, op: "createAssetTransfer",
		title: i18n.AssetRetMoveTitle, current: ui.TransfersPath, back: assetRetMoveBack, kind: "center"}
)

// assetRetFields are the fields the forms send besides the asset, the
// CSRF token and the key: the transfer's centers and receiver, the
// retirement's proceeds, the share, the dates and the text.
var assetRetFields = []string{ui.FieldAssetRetKind, ui.FieldAssetRetProceeds, ui.FieldAssetRetPercent, ui.FieldAssetRetCost,
	ui.FieldAssetRetCostCenter, ui.FieldAssetRetProfitCenter, ui.FieldAssetRetReceiver, ui.FieldAssetRetValueDate, ui.FieldAssetRetPostingDate,
	ui.FieldAssetRetText}

// assetRetTyped is a form as typed: its key, its values by field and
// what is wrong with each.
type assetRetTyped struct {
	key  string
	v    map[string]string
	errs map[string]ui.FormSaid
}

// fail records what is wrong with the field.
func (t *assetRetTyped) fail(field string, k i18n.Key) { t.errs[field] = ui.FormSaid{Key: k} }

// assetRetTypedOf reads what the form sent, each value trimmed but the
// text.
func assetRetTypedOf(r *http.Request, key string) assetRetTyped {
	t := assetRetTyped{key: key, v: map[string]string{}, errs: map[string]ui.FormSaid{}}
	for _, f := range assetRetFields {
		t.v[f] = strings.TrimSpace(r.PostForm.Get(f))
	}
	t.v[ui.FieldAssetRetText] = r.PostForm.Get(ui.FieldAssetRetText)
	return t
}

// assetRetBooks are the company's cost and profit centers a transfer's
// form finds a code in: the pick lists' for a person who reads them
// (pickedCodes), else the centers' own lists, which the form suggests.
type assetRetBooks struct {
	centers, profits       book
	findCenter, findProfit finder
}

// assetRetBooksFor are the books of the asset's company for a transfer's
// form, none for a retirement's.
func (s *Server) assetRetBooksFor(ctx context.Context, m me, k assetRetForm, a gen.Asset) assetRetBooks {
	if !k.transfer {
		return assetRetBooks{}
	}
	var b assetRetBooks
	b.centers, b.findCenter = s.pickedCodes(ctx, m, ui.LookupCostCenter, a.LegalEntityID, func() (book, finder) { return s.costCenters(ctx, a.LegalEntityID) })
	b.profits, b.findProfit = s.pickedCodes(ctx, m, ui.LookupProfitCenter, a.LegalEntityID, func() (book, finder) { return s.profitCenters(ctx, a.LegalEntityID) })
	return b
}

// assetRetBarred answers a person who may not post with the form's page
// saying so and no form, 403; it reports whether it did.
func (s *Server) assetRetBarred(w http.ResponseWriter, r *http.Request, p *person, m me, k assetRetForm) bool {
	if m.may(permPostAssets) {
		return false
	}
	s.render(w, r, http.StatusForbidden, ui.AssetRetFormPage(s.page(k.title, k.current, p, m), ui.AssetRetForm{Transfer: k.transfer, Barred: true}))
	return true
}

// assetRetRetireNew is the form that retires an asset.
func (s *Server) assetRetRetireNew(w http.ResponseWriter, r *http.Request, p *person) {
	s.assetRetNew(w, r, p, assetRetRetireForm)
}

// assetRetMoveNew is the form that transfers an asset.
func (s *Server) assetRetMoveNew(w http.ResponseWriter, r *http.Request, p *person) {
	s.assetRetNew(w, r, p, assetRetMoveForm)
}

// assetRetNew is the form the address's asset is for, fresh, with a key
// of its own; without an asset, the question which one.
func (s *Server) assetRetNew(w http.ResponseWriter, r *http.Request, p *person, k assetRetForm) {
	m, ok := s.whoami(w, r, p)
	if !ok || s.assetRetBarred(w, r, p, m, k) {
		return
	}
	raw := r.URL.Query().Get(ui.FieldAsset)
	if raw == "" {
		s.assetRetChoose(w, r, p, m, k)
		return
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		s.notFound(w, r)
		return
	}
	a, ok := s.assetRetAssetRead(w, r, p, m, id, k.back)
	if !ok {
		return
	}
	t := assetRetTyped{key: uuid.NewString(), v: map[string]string{ui.FieldAssetRetKind: k.kind}}
	var b assetRetBooks // a fresh form's books are what it suggests: nothing is read for a person who searches the lists
	if !searches(s.lookupOf(m, ui.LookupCostCenter)) {
		b = s.assetRetBooksFor(r.Context(), m, k, a)
	}
	s.showAssetRetForm(w, r, p, m, k, a, http.StatusOK, t, b, nil)
}

// assetRetChoose asks which asset the form is for: its company and its
// number, picked from the company's assets (pickedAsset). Both given
// and the asset found, it leads to the asset's form; otherwise it says
// what is missing, or that the number is no entry of the list.
func (s *Server) assetRetChoose(w http.ResponseWriter, r *http.Request, p *person, m me, k assetRetForm) {
	ctx, q := r.Context(), r.URL.Query()
	company, number := q.Get(ui.FieldCompany), strings.TrimSpace(q.Get(ui.FieldAssetRetNumber))
	c := ui.AssetRetChooser{Transfer: k.transfer, Number: number, Companies: companyOptions(s.companies(ctx, m), company),
		Assets: s.lookupOf(m, ui.LookupFixedAsset)}
	status := http.StatusOK
	if q.Has(ui.FieldAssetRetNumber) {
		le, err := uuid.Parse(company)
		switch {
		case err != nil:
			c.CompanyError = i18n.AssetRetCompanyNeeded
		case number == "":
			c.NumberError = i18n.AssetRetNumberNeeded
		default:
			id, bad := s.pickedAsset(ctx, m, le, number, i18n.AssetRetAssetUnknown, false)
			if bad == "" {
				http.Redirect(w, r, k.newFor(id.String()), http.StatusSeeOther)
				return
			}
			c.NumberError = bad
		}
		status = http.StatusUnprocessableEntity
	}
	s.render(w, r, status, ui.AssetRetChooserPage(s.page(k.title, k.current, p, m), c))
}

// showAssetRetForm renders the form with status for the asset: what was
// typed, what is wrong with it, a transfer's pick lists (its centers and
// its receiver searched in the asset's company), the centers suggested
// to a person who may not read those, and the API's refusal.
func (s *Server) showAssetRetForm(w http.ResponseWriter, r *http.Request, p *person, m me, k assetRetForm, a gen.Asset, status int, t assetRetTyped,
	b assetRetBooks, refusal *ui.Refusal) {
	f := ui.AssetRetForm{Transfer: k.transfer, Asset: assetRetFormAssetOf(m, a), CSRF: p.CSRF, Key: keptOrNew(t.key), Values: t.v, Errors: t.errs,
		Refusal: refusal}
	if k.transfer {
		f.Picks = ui.AssetRetPicks{CostCenters: s.lookupOf(m, ui.LookupCostCenter), ProfitCenters: s.lookupOf(m, ui.LookupProfitCenter),
			Assets: s.lookupOf(m, ui.LookupFixedAsset), Company: a.LegalEntityID.String()}
		if !searches(f.Picks.CostCenters) { // one permission reads both lists: a person suggested the one is suggested the other
			f.CostCenters, f.ProfitCenters = allocCodeOptions(b.centers), allocCodeOptions(b.profits)
		}
	}
	s.render(w, r, status, ui.AssetRetFormPage(s.page(k.title, k.current, p, m), f))
}

// assetRetRetireSend posts the retirement typed.
func (s *Server) assetRetRetireSend(w http.ResponseWriter, r *http.Request, p *person) {
	s.assetRetSend(w, r, p, assetRetRetireForm, s.assetRetRetirePost)
}

// assetRetMoveSend posts the transfer typed.
func (s *Server) assetRetMoveSend(w http.ResponseWriter, r *http.Request, p *person) {
	s.assetRetSend(w, r, p, assetRetMoveForm, s.assetRetMovePost)
}

// assetRetPost checks what was typed and, when nothing is wrong, sends
// it: the address of the document posted, or "" with what is wrong in t
// or, when nothing is, the API's answer that is no document.
type assetRetPost func(ctx context.Context, m me, a gen.Asset, t *assetRetTyped, b assetRetBooks) (string, any, error)

// assetRetSend sends the form for its asset: posted, the document's
// page says so; what the screen refuses is said on its field with the
// form's key kept; the API's refusal is said above the form with what
// was typed and a fresh key.
func (s *Server) assetRetSend(w http.ResponseWriter, r *http.Request, p *person, k assetRetForm, post assetRetPost) {
	key, ok := s.formKey(w, r, k.path, k.back.listText)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok || s.assetRetBarred(w, r, p, m, k) {
		return
	}
	id, err := uuid.Parse(r.PostForm.Get(ui.FieldAsset))
	if err != nil {
		// Not the page's form: nothing to keep or explain.
		s.render(w, r, http.StatusBadRequest, ui.Problem(s.chrome(r, i18n.RefusedTitle), i18n.RefusedTitle, i18n.ProblemInvoiceBody, k.path,
			k.back.listText))
		return
	}
	a, ok := s.assetRetAssetRead(w, r, p, m, id, k.back)
	if !ok {
		return
	}
	ctx := r.Context()
	t := assetRetTypedOf(r, key)
	b := s.assetRetBooksFor(ctx, m, k, a)
	done, res, err := post(ctx, m, a, &t, b)
	switch {
	case done != "":
		http.Redirect(w, r, done+"?done=posted", http.StatusSeeOther)
	case len(t.errs) > 0:
		s.showAssetRetForm(w, r, p, m, k, a, http.StatusUnprocessableEntity, t, b, nil)
	default:
		prob, show := s.refusal(w, r, p, k.op, res, err)
		if !show {
			return
		}
		t.key = ""
		s.showAssetRetForm(w, r, p, m, k, a, int(prob.Status), t, b, explainIn(i18n.AssetRetProblems, i18n.AssetRetPostRefused, prob, m))
	}
}
