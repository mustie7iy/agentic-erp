package web

import (
	"context"
	"net/http"
	"time"

	"github.com/a-h/templ"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A profit center's forms (ADR-0050 §11): its texts, changed at once
// (updateProfitCenter, a JSON merge patch of what differs from the
// center as read), and the requests that open a center change for a
// controller to approve: a new validity (redateProfitCenter), a lock or
// its lifting (lockProfitCenter, people's alone), another segment
// (moveProfitCenter) and further companies (assignProfitCenter). Each is
// a real form on a page of its own with the center's ETag as If-Match and
// its own idempotency key, so a double click or a resubmit replays the
// first answer; done, the center's page says so (a request: that it
// waits); refused, the form is drawn again, fresh from the API, with the
// refusal and what was typed. A person who may not change profit centers
// is told so with 403 and nothing is read (GET and POST alike).

// profitCtrForm is the form verb of a profit center, filled with what
// the center holds.
func (s *Server) profitCtrForm(verb string) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			s.notFound(w, r)
			return
		}
		m, ok := s.profitCtrMayChange(w, r, p, ui.ProfitCtrTitleOf(verb), profitCtrRequestBarred(verb))
		if !ok {
			return
		}
		s.showProfitCtrRequest(w, r, p, m, id, verb, http.StatusOK, nil)
	}
}

// profitCtrRequestBarred is a form's page for a person who may not change
// profit centers.
func profitCtrRequestBarred(verb string) func(ui.Shell) templ.Component {
	return func(sh ui.Shell) templ.Component {
		return ui.ProfitCtrRequestPage(sh, ui.ProfitCtrRequest{Verb: verb, Barred: true})
	}
}

// showProfitCtrRequest reads the center and renders the verb's form with
// status at the center's current ETag, holding what was typed (d, nil
// for a form not sent yet: what the center holds), its key (keptOrNew)
// and the API's refusal.
func (s *Server) showProfitCtrRequest(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, verb string, status int, d *profitCtrDraft) {
	c, tag, ok := s.readProfitCtr(w, r, p, m, id)
	if !ok {
		return
	}
	if d == nil {
		d = &profitCtrDraft{values: profitCtrHolds(c)}
	}
	f := ui.ProfitCtrRequest{Verb: verb, Action: ui.ProfitCenterFormPath(id.String(), verb), CSRF: p.CSRF, ETag: tag, Key: keptOrNew(d.key),
		Code: c.Code, Name: c.Name, Back: ui.ProfitCenterPath(id.String()), Values: d.values, Errors: d.errs, Refusal: d.refusal}
	ctx := r.Context()
	switch verb {
	case ui.ProfitCtrMove:
		f.Segments = profitCtrSegmentOptions(s.profitCtrSegmentsOf(ctx, m), "")
	case ui.ProfitCtrAssign:
		companies := s.companies(ctx, m)
		f.Companies, f.Assigned = profitCtrChoices(companies, d.companies, c.LegalEntityIds), profitCtrCompanyNames(c.LegalEntityIds, companies)
	}
	s.render(w, r, status, ui.ProfitCtrRequestPage(s.page(ui.ProfitCtrTitleOf(verb), ui.ProfitCentersPath, p, m), f))
}

// profitCtrHolds are what the center holds, as its forms are filled
// first: its texts, its validity and its segment.
func profitCtrHolds(c gen.ProfitCenter) map[string]string {
	v := map[string]string{ui.FieldProfitCtrName: c.Name, ui.FieldProfitCtrDescription: c.Description.Or(""), ui.FieldProfitCtrResponsible: c.Responsible}
	if d, ok := c.ValidFrom.Get(); ok {
		v[ui.FieldProfitCtrFrom] = d.Format(time.DateOnly)
	}
	if d, ok := c.ValidTo.Get(); ok {
		v[ui.FieldProfitCtrTo] = d.Format(time.DateOnly)
	}
	if sg, ok := c.SegmentID.Get(); ok {
		v[ui.FieldProfitCtrSegment] = sg.String()
	}
	return v
}

// profitCtrSend sends the verb's form: done, the center's page says so;
// not valid or refused, the form is drawn again with what was typed.
func (s *Server) profitCtrSend(verb string) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			s.notFound(w, r)
			return
		}
		ifMatch, key, ok := s.formFields(w, r, ui.ProfitCenterPath(id.String()), i18n.ProfitCtrBack)
		if !ok {
			return
		}
		m, ok := s.profitCtrMayChange(w, r, p, ui.ProfitCtrTitleOf(verb), profitCtrRequestBarred(verb))
		if !ok {
			return
		}
		c, _, ok := s.readProfitCtr(w, r, p, m, id)
		if !ok {
			return
		}
		d := readProfitCtrDraft(r.PostForm)
		res, err := s.sendProfitCtr(r.Context(), c, verb, ifMatch, key, &d)
		if !d.valid() {
			d.key = key
			s.showProfitCtrRequest(w, r, p, m, id, verb, http.StatusUnprocessableEntity, &d)
			return
		}
		switch res.(type) {
		case *gen.UpdateProfitCenterOKHeaders, *gen.LockCostCenterOKHeaders:
			http.Redirect(w, r, profitCtrDonePath(id, verb), http.StatusSeeOther)
			return
		}
		if prob, show := s.refusal(w, r, p, opProfitCtrVerbs[verb].ID, res, err); show {
			d.refuse(prob, m, i18n.ProfitCtrRequestRefused)
			s.showProfitCtrRequest(w, r, p, m, id, verb, int(prob.Status), &d)
		}
	}
}

// sendProfitCtr checks the verb's form before the API is called, so what
// is wrong stays on the page (d's errors, and nothing sent), then calls
// the verb's operation.
func (s *Server) sendProfitCtr(ctx context.Context, c gen.ProfitCenter, verb, ifMatch, key string, d *profitCtrDraft) (any, error) {
	v := d.values
	switch verb {
	case ui.ProfitCtrEdit:
		body := d.texts(c)
		if !d.valid() {
			return nil, nil
		}
		return s.API.UpdateProfitCenter(ctx, &body, gen.UpdateProfitCenterParams{ID: c.ID, IfMatch: ifMatch, IdempotencyKey: key})
	case ui.ProfitCtrRedate:
		body := gen.CenterRedate{ValidFrom: d.day(ui.FieldProfitCtrFrom, false), ValidTo: gen.OptNilDate{Set: true, Null: true}, Reason: d.reason()}
		if to := d.day(ui.FieldProfitCtrTo, false); to.Set {
			body.ValidTo = gen.NewOptNilDate(to.Value)
		}
		if !d.valid() {
			return nil, nil
		}
		return s.API.RedateProfitCenter(ctx, &body, gen.RedateProfitCenterParams{ID: c.ID, IfMatch: ifMatch, IdempotencyKey: key})
	case ui.ProfitCtrLock:
		if v[ui.FieldProfitCtrLocked] != ui.ProfitCtrLockOn && v[ui.FieldProfitCtrLocked] != ui.ProfitCtrLockOff {
			d.fail(ui.FieldProfitCtrLocked, i18n.ProfitCtrLockInvalid)
		}
		body := gen.ProfitCenterLock{ValidFrom: d.day(ui.FieldProfitCtrFrom, true).Value, ValidTo: d.day(ui.FieldProfitCtrTo, false),
			Locked: v[ui.FieldProfitCtrLocked] == ui.ProfitCtrLockOn, Reason: d.reason()}
		if !d.valid() {
			return nil, nil
		}
		return s.API.LockProfitCenter(ctx, &body, gen.LockProfitCenterParams{ID: c.ID, IfMatch: ifMatch, IdempotencyKey: key})
	case ui.ProfitCtrMove:
		body := gen.ProfitCenterMove{SegmentID: gen.NilUUID{Null: true}, Reason: d.reason()}
		if sg, ok := d.segment().Get(); ok {
			body.SegmentID = gen.NewNilUUID(sg)
		}
		if !d.valid() {
			return nil, nil
		}
		return s.API.MoveProfitCenter(ctx, &body, gen.MoveProfitCenterParams{ID: c.ID, IfMatch: ifMatch, IdempotencyKey: key})
	}
	// ui.ProfitCtrAssign: the routes are the verbs of opProfitCtrVerbs
	body := gen.ProfitCenterAssign{LegalEntityIds: d.chosen(), Reason: d.reason()}
	if !d.valid() {
		return nil, nil
	}
	return s.API.AssignProfitCenter(ctx, &body, gen.AssignProfitCenterParams{ID: c.ID, IfMatch: ifMatch, IdempotencyKey: key})
}

// texts checks the form of the center's texts and answers the merge
// patch of what differs from the center as read: an empty description
// clears it; nothing that differs is an empty patch, which the API
// refuses as nothing to change.
func (d *profitCtrDraft) texts(c gen.ProfitCenter) gen.CenterTextsUpdate {
	d.text(ui.FieldProfitCtrName, profitCtrMaxName, true)
	d.text(ui.FieldProfitCtrDescription, profitCtrMaxDescription, false)
	d.text(ui.FieldProfitCtrResponsible, profitCtrMaxName, true)
	v := d.values
	var body gen.CenterTextsUpdate
	if v[ui.FieldProfitCtrName] != c.Name {
		body.Name = gen.NewOptString(v[ui.FieldProfitCtrName])
	}
	if v[ui.FieldProfitCtrResponsible] != c.Responsible {
		body.Responsible = gen.NewOptString(v[ui.FieldProfitCtrResponsible])
	}
	body.Description = profitCtrDescription(v[ui.FieldProfitCtrDescription], c.Description)
	return body
}

// profitCtrDescription is a merge patch's description: absent when it is
// as it was, null when it is cleared, else the text.
func profitCtrDescription(typed string, was gen.OptString) gen.OptNilString {
	switch {
	case typed == was.Or(""):
		return gen.OptNilString{}
	case typed == "":
		return gen.OptNilString{Set: true, Null: true}
	}
	return gen.NewOptNilString(typed)
}
