package web

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A business partner's personal data (ADR-0079 §11, T100b; lane
// scrsales): its page under the customer's or the supplier's address
// says whether it is blocked or blanked, and offers a person who may
// block it the block (blockPersonalData) or the lifting of it
// (unblockPersonalData), each with a reason and the partner's ETag as
// If-Match. Whether something is open for the partner is the API's to
// say.

// permBlockPrivacy is the x-permission of both writes.
const permBlockPrivacy = "partner.privacy.block"

// privacyOps are the page's writes by verb.
var privacyOps = map[string]Operation{
	ui.PersonalDataBlock:   {ID: "blockPersonalData", HiddenBy: permBlockPrivacy, HumanOnly: true},
	ui.PersonalDataUnblock: {ID: "unblockPersonalData", HiddenBy: permBlockPrivacy, HumanOnly: true},
}

// privacyDone is the notice of what was just done.
var privacyDone = map[string]i18n.Key{ui.PersonalDataBlock: i18n.PrivacyDoneBlocked, ui.PersonalDataUnblock: i18n.PrivacyDoneUnblocked}

// privacyScreens are the operations of the page's routes, under both
// lists.
var privacyScreens = func() map[string][]Operation {
	page := []Operation{opMe, opGetPartner}
	screens := map[string][]Operation{}
	for _, base := range []string{ui.CustomersPath, ui.SuppliersPath} {
		screens["GET "+base+"/{id}/"+ui.PersonalDataSub] = page
		for verb, op := range privacyOps {
			screens["POST "+base+"/{id}/"+ui.PersonalDataSub+"/"+verb] = append([]Operation{op}, page...)
		}
	}
	return screens
}()

// privacyRoutes routes the page; routes.go's screenRoutes calls it.
func (s *Server) privacyRoutes(route func(string, http.HandlerFunc)) {
	for _, base := range []string{ui.CustomersPath, ui.SuppliersPath} {
		route("GET "+base+"/{id}/"+ui.PersonalDataSub, s.signedIn(s.personalData(base)))
		for verb := range privacyOps {
			route("POST "+base+"/{id}/"+ui.PersonalDataSub+"/"+verb, s.signedIn(s.csrf(s.blockPrivacy(base, verb))))
		}
	}
}

// personalData is the page of the partner under base.
func (s *Server) personalData(base string) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			s.notFound(w, r)
			return
		}
		m, ok := s.whoami(w, r, p)
		if !ok {
			return
		}
		s.showPrivacy(w, r, p, m, base, id, http.StatusOK, supplierTyped{}, nil)
	}
}

// privacyReading is how the page names a partner it cannot read.
func privacyReading(base string) partnerReading {
	if base == ui.SuppliersPath {
		return partnerReading{one: i18n.PrivacyTitle, list: i18n.SupplierTitle, refused: i18n.PrivacyDocRefused, path: base, problems: i18n.SupplierProblems}
	}
	return partnerReading{one: i18n.PrivacyTitle, list: i18n.CustomerTitle, refused: i18n.PrivacyDocRefused, path: base, problems: i18n.CustomerProblems}
}

// showPrivacy reads the partner and renders the page with status, its
// form holding what was typed.
func (s *Server) showPrivacy(w http.ResponseWriter, r *http.Request, p *person, m me, base string, id uuid.UUID, status int, t supplierTyped,
	refused *ui.Refusal) {
	bp, tag, ok := s.readPartner(w, r, p, m, id, privacyReading(base))
	if !ok {
		return
	}
	pp := ui.PersonalDataPage{Number: bp.Number, Name: bp.Name, Base: base, Back: base + "/" + id.String(),
		Status: labelOf(supplierStatuses, bp.Status), Done: privacyDone[r.URL.Query().Get("done")], Refusal: refused}
	if at, ok := bp.PersonalDataBlockedAt.Get(); ok {
		pp.Blocked = &at
	}
	if at, ok := bp.PersonalDataDeletedAt.Get(); ok {
		pp.Deleted = &at
	}
	verb := ui.PersonalDataBlock
	if pp.Blocked != nil {
		verb = ui.PersonalDataUnblock
	}
	switch {
	case pp.Deleted != nil:
	case !m.may(permBlockPrivacy):
		pp.Why = i18n.PrivacyNotAllowed
	default:
		pp.Action = &ui.SupplierAction{Verb: verb, Action: ui.PersonalDataPath(base, id.String()) + "/" + verb, CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
		if t.verb == verb {
			pp.Action.Text, pp.Action.TextError = t.text, t.textErr
		}
	}
	s.render(w, r, status, ui.PersonalData(s.page(i18n.PrivacyTitle, base, p, m), pp))
}

// blockPrivacy blocks the personal data or lifts its block, with the
// reason typed: done, the page says so; refused, it says why with the
// reason kept.
func (s *Server) blockPrivacy(base, verb string) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			s.notFound(w, r)
			return
		}
		page := ui.PersonalDataPath(base, id.String())
		ifMatch, key, ok := s.formFields(w, r, page, i18n.SalesDataBack)
		if !ok {
			return
		}
		m, ok := s.whoami(w, r, p)
		if !ok {
			return
		}
		t := supplierTyped{verb: verb, text: r.PostForm.Get(ui.FieldComment)}
		if t.textErr = reasonError(t.text, true); t.textErr != "" {
			s.showPrivacy(w, r, p, m, base, id, http.StatusUnprocessableEntity, t, nil)
			return
		}
		var res any
		body := &gen.ReasonInput{Reason: t.text}
		if verb == ui.PersonalDataBlock {
			res, err = s.API.BlockPersonalData(r.Context(), body, gen.BlockPersonalDataParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
		} else { // ui.PersonalDataUnblock: the routes are the verbs of privacyOps
			res, err = s.API.UnblockPersonalData(r.Context(), body, gen.UnblockPersonalDataParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
		}
		if _, done := res.(*gen.BlockPersonalDataOKHeaders); done { // both answer the partner so
			http.Redirect(w, r, page+"?done="+verb, http.StatusSeeOther)
			return
		}
		if prob, show := s.refusal(w, r, p, privacyOps[verb].ID, res, err); show {
			s.showPrivacy(w, r, p, m, base, id, int(prob.Status), t, explainIn(i18n.PrivacyProblems, i18n.PrivacyRefused, prob, m))
		}
	}
}
