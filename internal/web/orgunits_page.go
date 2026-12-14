package web

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// An org unit's page (getOrgUnit; batch 123, lane orgunits; ADR-0003): its
// kind, its company and its parent by name, a plant's region, and the
// units under it (its company's units, listOrgUnits, kept by their
// parent here: the API filters by no parent). With who the person is and
// the companies' names, four reads. For a person who may manage the
// organisation, its change form and the decision its status allows:
// activate an inactive unit (it cannot go back to inactive), block an
// active one with the reason the API records, unblock a blocked one;
// each at the version the page read (If-Match) with its own idempotency
// key.

// orgUnitDone is the notice of what was just done, by the address's word.
var orgUnitDone = map[string]i18n.Key{"created": i18n.OrgUnitDoneCreated, "changed": i18n.OrgUnitDoneChanged,
	ui.OrgUnitActivate: i18n.OrgUnitDoneActivated, ui.OrgUnitBlock: i18n.OrgUnitDoneBlocked, ui.OrgUnitUnblock: i18n.OrgUnitDoneUnblocked}

// orgUnitStatusVerbs are the decision each status allows (the API's
// lifecycle: inactive until activated, active and blocked back and
// forth).
var orgUnitStatusVerbs = map[string]string{"inactive": ui.OrgUnitActivate, "active": ui.OrgUnitBlock, "blocked": ui.OrgUnitUnblock}

// orgUnitTyped is what the person sent in a decision's form that the
// screen refused before the API: the verb, the reason, what is wrong
// with it, and the key it was sent with (nothing was sent under it, so
// the form keeps it).
type orgUnitTyped struct {
	verb, text, key string
	textErr         i18n.Key
}

// orgUnitDoc is a unit's page.
func (s *Server) orgUnitDoc(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showOrgUnit(w, r, p, m, id, http.StatusOK, orgUnitTyped{}, nil)
}

// readOrgUnit reads the unit and its ETag. ok is false when the answer
// is already written: not found, or the refusal on a page of its own
// with the way back to the list.
func (s *Server) readOrgUnit(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, title i18n.Key) (gen.OrgUnit, string, bool) {
	res, err := s.API.GetOrgUnit(r.Context(), gen.GetOrgUnitParams{ID: id})
	d := docRead{op: "getOrgUnit", list: ui.OrgUnitsPath, title: title, heading: i18n.OrgUnitDocRefused, back: i18n.OrgUnitBack}
	return readTagged(s, w, r, p, m, d, res, err, func(h *gen.GetOrgUnitOKHeaders) (gen.OrgUnit, string) {
		return h.Response, h.ETag.Or(etag.Format(h.Response.Version))
	})
}

// showOrgUnit reads the unit and renders its page with status: its
// decision fresh (the unit's current ETag, a new idempotency key unless
// the screen refused what was sent) holding what the person typed, and
// the API's refusal of what they asked.
func (s *Server) showOrgUnit(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, t orgUnitTyped, refused *ui.Refusal) {
	u, tag, ok := s.readOrgUnit(w, r, p, m, id, i18n.OrgUnitOne)
	if !ok {
		return
	}
	ctx := r.Context()
	companies := s.companies(ctx, m)
	up := ui.OrgUnitPage{Code: u.Code, Name: u.Name, Region: u.Region.Or(""), Company: companies[u.LegalEntityID], Kind: labelOf(orgUnitKinds, u.Kind),
		Status: labelOf(lifecycleStatuses, u.Status), UpdatedAt: u.UpdatedAt, Done: orgUnitDone[r.URL.Query().Get("done")], Refusal: refused}
	if up.Company != "" {
		up.CompanyPath = ui.CompanyPath(u.LegalEntityID.String())
	}
	units, read := s.orgUnitsOf(ctx, u.LegalEntityID)
	up.ChildrenUnread = !read
	orgUnitFamily(u, units, companies, &up)
	if m.may(permManageOrg) {
		up.Edit = ui.OrgUnitPart(id.String(), ui.OrgUnitEdit)
		up.Actions = orgUnitActions(u.Status, func(verb string) string { return ui.OrgUnitPart(id.String(), verb) }, p, tag, t, false)
	}
	s.render(w, r, status, ui.OrgUnit(s.page(i18n.OrgUnitOne, ui.OrgUnitsPath, p, m), up))
}

// orgUnitFamily fills the unit's parent (by code and name, linked) and
// its children among its company's units.
func orgUnitFamily(u gen.OrgUnit, units []gen.OrgUnit, companies map[uuid.UUID]string, up *ui.OrgUnitPage) {
	parent, hasParent := u.ParentID.Get()
	var children []gen.OrgUnit
	for _, o := range units {
		if hasParent && o.ID == parent {
			up.Parent, up.ParentPath = codeName(o.Code, o.Name), orgUnitPath(o.ID)
		}
		if p, ok := o.ParentID.Get(); ok && p == u.ID {
			children = append(children, o)
		}
	}
	if hasParent && up.Parent == "" {
		// Not among the units read: named by its id, linked to its page.
		up.Parent, up.ParentPath = parent.String(), orgUnitPath(parent)
	}
	up.Children = orgUnitRowsOf(children, companies)
}

// orgUnitActions are the decision a unit's or a company's status allows,
// fresh at the ETag with its own key, holding what was typed in it when
// the screen refused it (and its key, under which nothing was sent);
// none for a status the workspace does not know.
func orgUnitActions(status string, path func(string) string, p *person, tag string, t orgUnitTyped, company bool) []ui.OrgUnitAction {
	verb, known := orgUnitStatusVerbs[status]
	if !known {
		return nil
	}
	a := ui.OrgUnitAction{Verb: verb, Action: path(verb), CSRF: p.CSRF, ETag: tag, Key: uuid.NewString(), Company: company}
	if t.verb == verb {
		a.Text, a.TextError, a.Key = t.text, t.textErr, keptOrNew(t.key)
	}
	return []ui.OrgUnitAction{a}
}

// orgUnitDecide takes the decision verb on the unit at the version the
// page read with the form's own key: done, the unit's page says so; a
// block without its reason, the page says so with the key kept;
// refused, the page is drawn again fresh with the refusal.
func (s *Server) orgUnitDecide(verb string) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			s.notFound(w, r)
			return
		}
		ifMatch, key, ok := s.formFields(w, r, orgUnitPath(id), i18n.OrgUnitBack)
		if !ok {
			return
		}
		m, ok := s.whoami(w, r, p)
		if !ok {
			return
		}
		t := orgUnitTyped{verb: verb, text: r.PostForm.Get(ui.FieldComment)}
		if t.textErr = reasonError(t.text, verb == ui.OrgUnitBlock); t.textErr != "" {
			t.key = key
			s.showOrgUnit(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil)
			return
		}
		res, err := s.orgUnitSend(r, false, verb, id, ifMatch, key, t.text)
		if _, done := res.(*gen.UpdateOrgUnitOKHeaders); done {
			http.Redirect(w, r, orgUnitPath(id)+"?done="+verb, http.StatusSeeOther)
			return
		}
		if prob, show := s.refusal(w, r, p, orgUnitVerbOps[verb], res, err); show {
			s.showOrgUnit(w, r, p, m, id, int(prob.Status), orgUnitTyped{verb: verb, text: t.text},
				explainIn(i18n.OrgUnitProblems, i18n.OrgUnitDecisionRefused, prob, m))
		}
	}
}

// orgUnitSend sends the decision verb (one of orgUnitVerbs: the routes)
// on the unit, or on the company when company is set.
func (s *Server) orgUnitSend(r *http.Request, company bool, verb string, id uuid.UUID, ifMatch, key, reason string) (any, error) {
	ctx, why := r.Context(), &gen.ReasonInput{Reason: reason}
	switch {
	case company && verb == ui.OrgUnitActivate:
		return s.API.ActivateLegalEntity(ctx, gen.ActivateLegalEntityParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	case company && verb == ui.OrgUnitBlock:
		return s.API.BlockLegalEntity(ctx, why, gen.BlockLegalEntityParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	case company:
		return s.API.UnblockLegalEntity(ctx, gen.UnblockLegalEntityParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	case verb == ui.OrgUnitActivate:
		return s.API.ActivateOrgUnit(ctx, gen.ActivateOrgUnitParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	case verb == ui.OrgUnitBlock:
		return s.API.BlockOrgUnit(ctx, why, gen.BlockOrgUnitParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	}
	return s.API.UnblockOrgUnit(ctx, gen.UnblockOrgUnitParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
}
