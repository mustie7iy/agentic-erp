package web

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The form that changes an asset (updateAsset; batch 122, lane
// fixedassets; ADR-0057 §7, T57b, T57j; SAP AS02): its description, its
// depreciation start in every ledger, and its terms per ledger (method,
// useful life, declining factor, residual value), with the fiscal year
// and period a change in estimate applies from once depreciation is
// booked in the ledger. It opens on the asset as it is and sends only
// what the person changed (a merge patch), at the version it was opened
// at (If-Match), so a change made meanwhile is refused (412) rather than
// overwritten unseen. Residual values and factors are read as typed in
// the person's locale, without a sign; the workspace computes nothing,
// and every rule is the API's: terms fixed once depreciation is booked
// (assets.terms_in_use), a change in estimate only from a later period
// (assets.change_not_prospective), never a special one.

// fixedAssetEditBarred answers a person who may not change assets with
// the form's page that says so (403), reading nothing more; false when
// they may.
func (s *Server) fixedAssetEditBarred(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID) bool {
	if m.may(permFixedAssetChange) {
		return false
	}
	s.render(w, r, http.StatusForbidden, ui.ChangeFixedAsset(s.page(i18n.FixedAssetEditTitle, ui.FixedAssetsPath, p, m),
		ui.FixedAssetChange{Asset: fixedAssetPath(id), Barred: true}))
	return true
}

// fixedAssetEditOpen is the asset's id from the address and who the
// person is, for a person who may change assets; ok is false when the
// answer is already written.
func (s *Server) fixedAssetEditOpen(w http.ResponseWriter, r *http.Request, p *person) (uuid.UUID, me, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return uuid.Nil, me{}, false
	}
	m, ok := s.whoami(w, r, p)
	return id, m, ok && !s.fixedAssetEditBarred(w, r, p, m, id)
}

// fixedAssetEdit is the form, holding the asset as it is.
func (s *Server) fixedAssetEdit(w http.ResponseWriter, r *http.Request, p *person) {
	id, m, ok := s.fixedAssetEditOpen(w, r, p)
	if !ok {
		return
	}
	a, tag, ok := s.readFixedAsset(w, r, p, m, id, i18n.FixedAssetEditTitle)
	if !ok {
		return
	}
	loc, _ := i18n.From(r.Context()) // every request has its locale (localized)
	f := fixedAssetChangeOf(a, p, tag, "")
	f.Values, f.Fiscal = fixedAssetAsIs(loc, a), s.fiscalPicks(r.Context(), m, a.LegalEntityID.String(), nil)
	s.render(w, r, http.StatusOK, ui.ChangeFixedAsset(s.page(i18n.FixedAssetEditTitle, ui.FixedAssetsPath, p, m), f))
}

// fixedAssetChangeOf is the form of the asset at the ETag, with its
// idempotency key (a new one for "").
func fixedAssetChangeOf(a gen.Asset, p *person, tag, key string) ui.FixedAssetChange {
	f := ui.FixedAssetChange{Asset: fixedAssetPath(a.ID), Number: a.AssetNumber, Action: ui.FixedAssetPart(a.ID.String(), ui.FixedAssetEdit),
		CSRF: p.CSRF, ETag: tag, Key: keptOrNew(key), Errors: map[string]ui.FormSaid{}}
	for _, t := range a.Terms {
		f.Ledgers = append(f.Ledgers, ui.FixedAssetLedger{Code: t.LedgerCode, Name: t.LedgerName, Currency: t.ResidualValue.Currency,
			Booked: fixedAssetBooked(t)})
	}
	return f
}

// fixedAssetStartOf is the depreciation start the form holds: the one
// every ledger shares, "" when they differ or none has one.
func fixedAssetStartOf(a gen.Asset) string {
	start := ""
	for i, t := range a.Terms {
		day := ""
		if d, ok := t.DepreciationStart.Get(); ok {
			day = d.Format(time.DateOnly)
		}
		if i > 0 && day != start {
			return ""
		}
		start = day
	}
	return start
}

// fixedAssetAsIs are the form's values for the asset as it is, its
// amounts and factors written in the locale.
func fixedAssetAsIs(loc i18n.Locale, a gen.Asset) map[string]string {
	v := map[string]string{ui.FieldFixedAssetDescription: a.Description, ui.FieldFixedAssetStart: fixedAssetStartOf(a)}
	for i, t := range a.Terms {
		n := i + 1
		v[ui.FixedAssetLineField(ui.FieldFixedAssetMethod, n)] = t.Method
		v[ui.FixedAssetLineField(ui.FieldFixedAssetLife, n)] = strconv.Itoa(int(t.UsefulLifeMonths))
		v[ui.FixedAssetLineField(ui.FieldFixedAssetFactor, n)] = loc.AmountInput(t.DecliningFactor.Or(""))
		v[ui.FixedAssetLineField(ui.FieldFixedAssetResidual, n)] = loc.AmountInput(t.ResidualValue.Amount)
	}
	return v
}

// fixedAssetSave sends what the person changed: done, the asset's page
// says so; not valid, the form says what is wrong with its key kept
// (nothing was sent under it); refused, the form is drawn again on the
// asset as it is now, with what was typed, the refusal and a new key
// (the API keeps its refusal under the one sent).
func (s *Server) fixedAssetSave(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, ui.FixedAssetPart(id.String(), ui.FixedAssetEdit), i18n.FixedAssetBackTo)
	if !ok {
		return
	}
	if id, m, ok := s.fixedAssetEditOpen(w, r, p); ok {
		s.fixedAssetSend(w, r, p, m, id, ifMatch, key)
	}
}

// fixedAssetSend reads the asset, and sends the changes typed against it.
func (s *Server) fixedAssetSend(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, ifMatch, key string) {
	shell := s.page(i18n.FixedAssetEditTitle, ui.FixedAssetsPath, p, m)
	a, _, ok := s.readFixedAsset(w, r, p, m, id, i18n.FixedAssetEditTitle)
	if !ok {
		return
	}
	loc, _ := i18n.From(r.Context()) // every request has its locale (localized)
	f := fixedAssetChangeOf(a, p, ifMatch, key)
	body := fixedAssetPatch(loc, r, a, &f)
	if body == nil {
		f.Fiscal = s.fiscalPicks(r.Context(), m, a.LegalEntityID.String(), nil)
		s.render(w, r, http.StatusUnprocessableEntity, ui.ChangeFixedAsset(shell, f))
		return
	}
	res, err := s.API.UpdateAsset(r.Context(), body, gen.UpdateAssetParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, done := res.(*gen.UpdateAssetOKHeaders); done {
		http.Redirect(w, r, fixedAssetPath(id)+"?done=changed", http.StatusSeeOther)
		return
	}
	prob, show := s.refusal(w, r, p, "updateAsset", res, err)
	if !show {
		return
	}
	now, tag, ok := s.readFixedAsset(w, r, p, m, id, i18n.FixedAssetEditTitle)
	if !ok {
		return
	}
	again := fixedAssetChangeOf(now, p, tag, "")
	again.Values, again.Refusal = f.Values, explainIn(i18n.FixedAssetProblems, i18n.FixedAssetChangeRefused, prob, m)
	again.Fiscal = s.fiscalPicks(r.Context(), m, now.LegalEntityID.String(), nil)
	s.render(w, r, int(prob.Status), ui.ChangeFixedAsset(shell, again))
}

// fixedAssetPatch is the merge patch of what the person changed against
// the asset as it is, or nil with what is wrong said on the form
// (nothing changed is said on the description).
func fixedAssetPatch(loc i18n.Locale, r *http.Request, a gen.Asset, f *ui.FixedAssetChange) *gen.AssetUpdate {
	f.Values = map[string]string{}
	typed := func(name string) string {
		v := strings.TrimSpace(r.PostForm.Get(name))
		f.Values[name] = v
		return v
	}
	var body gen.AssetUpdate
	switch desc := typed(ui.FieldFixedAssetDescription); {
	case desc == "":
		f.Errors[ui.FieldFixedAssetDescription] = ui.FormSaid{Key: i18n.FixedAssetDescriptionNeeded}
	case desc != a.Description:
		body.Description = gen.NewOptString(desc)
	}
	body.DepreciationStart = fixedAssetStartPatch(typed(ui.FieldFixedAssetStart), fixedAssetStartOf(a), f.Errors)
	for i, t := range a.Terms {
		if line, changed := fixedAssetTermsPatch(loc, typed, i+1, t, f.Errors); changed {
			body.Terms = append(body.Terms, line)
		}
	}
	if len(f.Errors) > 0 {
		return nil
	}
	if !body.Description.Set && !body.DepreciationStart.Set && len(body.Terms) == 0 {
		f.Errors[ui.FieldFixedAssetDescription] = ui.FormSaid{Key: i18n.FixedAssetNothingChanged}
		return nil
	}
	return &body
}

// fixedAssetStartPatch is the depreciation start to send: unset when it
// is as it was, null when it was cleared (from the capitalisation date
// again), else the day typed.
func fixedAssetStartPatch(typed, was string, errs map[string]ui.FormSaid) gen.OptNilDate {
	if typed == was {
		return gen.OptNilDate{}
	}
	if typed == "" {
		var cleared gen.OptNilDate
		cleared.SetToNull()
		return cleared
	}
	day, err := time.Parse(time.DateOnly, typed)
	if err != nil {
		errs[ui.FieldFixedAssetStart] = ui.FormSaid{Key: i18n.FixedAssetStartInvalid}
		return gen.OptNilDate{}
	}
	return gen.NewOptNilDate(day)
}
