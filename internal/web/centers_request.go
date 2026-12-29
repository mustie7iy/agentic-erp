package web

import (
	"context"
	"net/http"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A cost center's forms, by verb: its texts (updateCostCenter), changed
// at once and recorded in the audit trail; and the requests a controller
// approves (ADR-0050 §11), each of which opens a pending center change
// and its approval request: a new validity (redateCostCenter), its locks
// from a date (lockCostCenter, a person's decision alone) and another
// profit center or category from a date (moveCostCenter). Each is a real
// form with the center's ETag as If-Match and an idempotency key it keeps
// until the API answers, so a double click or a resubmit replays the first
// answer; the API keeps a refusal under the key too, so the form refused
// takes a new one. Done, the center's page says so (a request as waiting, never as
// applied); refused, the form is drawn again, the center read anew, with
// the refusal and what was typed. A lock's and a move's date starts on
// the company's date today. A person who may not change cost centers is
// told so with 403, and nothing is read for them.

// The shapes of a lock's choice, of a move's profit center (none, or one
// by its id) and of the box that ends no validity.
var (
	centerLockChoice = regexp.MustCompile(`^(lock|unlock)$`)
	centerMoveProfit = regexp.MustCompile(`^(none|[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12})$`)
	centerTicked     = regexp.MustCompile(`^true$`)
)

// centerReason is why a request is made, which the approver reads.
var centerReason = supplierField{name: ui.FieldCenterReason, api: "reason", required: true, max: 2000}

// centerVerbFields are each form's fields, with the API's name of each.
var centerVerbFields = map[string][]supplierField{
	ui.CenterEdit: {
		{name: ui.FieldCenterName, api: "name", required: true, max: 100},
		{name: ui.FieldCenterResponsible, api: "responsible", required: true, max: 100},
		{name: ui.FieldCenterDescription, api: "description", max: 500},
	},
	ui.CenterRedate: {
		{name: ui.FieldCenterFrom, api: "valid_from", date: true},
		{name: ui.FieldCenterTo, api: "valid_to", date: true},
		{name: ui.FieldCenterOpenEnd, max: 4, shape: centerTicked},
		centerReason,
	},
	ui.CenterLock: {
		{name: ui.FieldCenterFrom, api: "valid_from", required: true, date: true},
		{name: ui.FieldCenterTo, api: "valid_to", date: true},
		{name: ui.FieldCenterLockCost, api: "lock_actual_cost", max: 6, shape: centerLockChoice},
		{name: ui.FieldCenterLockRevenue, api: "lock_actual_revenue", max: 6, shape: centerLockChoice},
		{name: ui.FieldCenterLockPlan, api: "lock_plan", max: 6, shape: centerLockChoice},
		centerReason,
	},
	ui.CenterMove: {
		{name: ui.FieldCenterFrom, api: "valid_from", required: true, date: true},
		{name: ui.FieldProfitCenter, api: "profit_center_id", max: 36, shape: centerMoveProfit},
		{name: ui.FieldCenterCategory, api: "category", max: 10, shape: centerCategoryForm, fold: strings.ToUpper},
		centerReason,
	},
}

// centerVerbForm is the form verb of a cost center.
func (s *Server) centerVerbForm(verb string) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			s.notFound(w, r)
			return
		}
		m, ok := s.centerMayChange(w, r, p, verb)
		if !ok {
			return
		}
		c, tag, ok := s.readCenter(w, r, p, m, id)
		if !ok {
			return
		}
		d := supplierDraft{fields: centerVerbFields[verb], values: map[string]string{}, errs: map[string]i18n.Key{}}
		switch verb {
		case ui.CenterEdit:
			d.values[ui.FieldCenterName], d.values[ui.FieldCenterResponsible] = c.Name, c.Responsible
			d.values[ui.FieldCenterDescription] = c.Description.Or("")
		case ui.CenterLock, ui.CenterMove:
			d.values[ui.FieldCenterFrom] = s.today(r.Context(), m, c.LegalEntityID.String())
		}
		s.showCenterVerb(w, r, p, m, http.StatusOK, verb, c, tag, uuid.NewString(), d)
	}
}

// centerMayChange reads the signed-in person; ok is false when the answer
// is written: the API's own, or, for a person who may not change cost
// centers, the form's page that says so with 403.
func (s *Server) centerMayChange(w http.ResponseWriter, r *http.Request, p *person, verb string) (me, bool) {
	m, ok := s.whoami(w, r, p)
	if ok && !m.may(permChangeCenters) {
		s.render(w, r, http.StatusForbidden, ui.CostCenterRequest(s.page(i18n.CenterOne, ui.CostCentersPath, p, m),
			ui.CenterRequestForm{Verb: verb, Barred: true}))
		return m, false
	}
	return m, ok
}

// showCenterVerb renders the form verb of the cost center with status:
// its ETag the center's as just read, holding what was typed and the key
// it is sent with; a move offers the company's active profit centers.
func (s *Server) showCenterVerb(w http.ResponseWriter, r *http.Request, p *person, m me, status int, verb string, c gen.CostCenter, tag, key string,
	d supplierDraft) {
	f := ui.CenterRequestForm{Verb: verb, ID: c.ID.String(), Code: c.Code, Name: c.Name, CSRF: p.CSRF, ETag: tag, Key: key, Values: d.values,
		Errors: d.errs, Refusal: d.refusal}
	if verb == ui.CenterMove {
		f.Profits = s.centerProfitOptions(r.Context(), c.LegalEntityID, d.values[ui.FieldProfitCenter])
		f.Categories = s.lookupList(r.Context(), m, ui.LookupCostCenterCategory, uuid.Nil)
	}
	s.render(w, r, status, ui.CostCenterRequest(s.page(i18n.CenterOne, ui.CostCentersPath, p, m), f))
}

// centerVerbSend sends the form verb of a cost center.
func (s *Server) centerVerbSend(verb string) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			s.notFound(w, r)
			return
		}
		ifMatch, key, ok := s.formFields(w, r, ui.CostCenterRequestPath(id.String(), verb), i18n.CenterBack)
		if !ok {
			return
		}
		m, ok := s.centerMayChange(w, r, p, verb)
		if !ok {
			return
		}
		c, tag, ok := s.readCenter(w, r, p, m, id)
		if !ok {
			return
		}
		d := readPartnerDraft(r.PostForm, centerVerbFields[verb])
		d.check()
		centerAtLeastOne(verb, &d)
		s.centerCategoryListed(r.Context(), m, &d)
		if !d.valid() {
			s.showCenterVerb(w, r, p, m, http.StatusUnprocessableEntity, verb, c, tag, key, d)
			return
		}
		res, err := centerSenders[verb](r.Context(), s.API, id, ifMatch, key, d.values)
		switch res.(type) {
		case *gen.UpdateCostCenterOKHeaders, *gen.LockCostCenterOKHeaders:
			http.Redirect(w, r, centerPath(id)+"?"+centerDoneField+"="+verb, http.StatusSeeOther)
			return
		}
		if prob, show := s.refusal(w, r, p, opCenterVerbs[verb].ID, res, err); show {
			d.refused(prob)
			d.refusal = explainIn(i18n.CenterProblems, i18n.CenterRequestRefused, prob, m)
			// The API keeps the refusal under the key: what is sent
			// again, corrected, is another request.
			s.showCenterVerb(w, r, p, m, int(prob.Status), verb, c, tag, uuid.NewString(), d)
		}
	}
}

// centerAtLeastOne says what a request that asks for nothing lacks: a
// new validity a date or the open end (not both an end and none), locks
// one of the three, a move a profit center or a category.
func centerAtLeastOne(verb string, d *supplierDraft) {
	v := d.values
	switch {
	case verb == ui.CenterRedate && v[ui.FieldCenterTo] != "" && v[ui.FieldCenterOpenEnd] != "":
		d.errs[ui.FieldCenterOpenEnd] = i18n.CenterEndAndOpen
	case verb == ui.CenterRedate && v[ui.FieldCenterFrom] == "" && v[ui.FieldCenterTo] == "" && v[ui.FieldCenterOpenEnd] == "":
		d.errs[ui.FieldCenterFrom] = i18n.CenterRedateNothing
	case verb == ui.CenterLock && v[ui.FieldCenterLockCost] == "" && v[ui.FieldCenterLockRevenue] == "" && v[ui.FieldCenterLockPlan] == "":
		d.errs[ui.FieldCenterLockCost] = i18n.CenterLockNothing
	case verb == ui.CenterMove && v[ui.FieldProfitCenter] == "" && v[ui.FieldCenterCategory] == "":
		d.errs[ui.FieldProfitCenter] = i18n.CenterMoveNothing
	}
}

// centerSender sends one form's checked values to the API.
type centerSender func(ctx context.Context, api gen.Invoker, id uuid.UUID, ifMatch, key string, v map[string]string) (any, error)

// centerSenders are the forms' calls by verb; check took every date and
// id they read.
var centerSenders = map[string]centerSender{
	ui.CenterEdit:   centerSendTexts,
	ui.CenterRedate: centerSendRedate,
	ui.CenterLock:   centerSendLock,
	ui.CenterMove:   centerSendMove,
}

// centerSendTexts changes the texts: an empty description clears it.
func centerSendTexts(ctx context.Context, api gen.Invoker, id uuid.UUID, ifMatch, key string, v map[string]string) (any, error) {
	body := gen.CenterTextsUpdate{Name: gen.NewOptString(v[ui.FieldCenterName]), Responsible: gen.NewOptString(v[ui.FieldCenterResponsible]),
		Description: gen.NewOptNilString(v[ui.FieldCenterDescription])}
	if v[ui.FieldCenterDescription] == "" {
		body.Description.SetToNull()
	}
	return api.UpdateCostCenter(ctx, &body, gen.UpdateCostCenterParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
}

// centerSendRedate requests a new validity: its start, its end, or no
// end.
func centerSendRedate(ctx context.Context, api gen.Invoker, id uuid.UUID, ifMatch, key string, v map[string]string) (any, error) {
	body := gen.CenterRedate{ValidFrom: dayOf(v[ui.FieldCenterFrom]), Reason: v[ui.FieldCenterReason]}
	if to := dayOf(v[ui.FieldCenterTo]); to.Set {
		body.ValidTo = gen.NewOptNilDate(to.Value)
	}
	if v[ui.FieldCenterOpenEnd] != "" {
		body.ValidTo.SetToNull()
	}
	return api.RedateCostCenter(ctx, &body, gen.RedateCostCenterParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
}

// centerSendLock requests the locks from a date: each set, cleared or
// left out.
func centerSendLock(ctx context.Context, api gen.Invoker, id uuid.UUID, ifMatch, key string, v map[string]string) (any, error) {
	body := gen.CostCenterLock{ValidFrom: dayOf(v[ui.FieldCenterFrom]).Value, ValidTo: dayOf(v[ui.FieldCenterTo]), Reason: v[ui.FieldCenterReason],
		LockActualCost: centerFlag(v[ui.FieldCenterLockCost]), LockActualRevenue: centerFlag(v[ui.FieldCenterLockRevenue]),
		LockPlan: centerFlag(v[ui.FieldCenterLockPlan])}
	return api.LockCostCenter(ctx, &body, gen.LockCostCenterParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
}

// centerFlag is a lock's choice as the API takes it: set, cleared or
// absent.
func centerFlag(v string) gen.OptBool {
	if v == "" {
		return gen.OptBool{}
	}
	return gen.NewOptBool(v == ui.CenterSet)
}

// centerSendMove requests another profit center (or none) or category
// from a date.
func centerSendMove(ctx context.Context, api gen.Invoker, id uuid.UUID, ifMatch, key string, v map[string]string) (any, error) {
	body := gen.CostCenterMove{ValidFrom: dayOf(v[ui.FieldCenterFrom]).Value, Category: optText(v[ui.FieldCenterCategory]), Reason: v[ui.FieldCenterReason]}
	switch profit := v[ui.FieldProfitCenter]; profit {
	case "":
	case ui.CenterNoProfit:
		body.ProfitCenterID.SetToNull()
	default:
		body.ProfitCenterID = gen.NewOptNilUUID(uuid.MustParse(profit))
	}
	return api.MoveCostCenter(ctx, &body, gen.MoveCostCenterParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
}
