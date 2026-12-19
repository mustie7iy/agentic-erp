package web

import (
	"net/http"
	"regexp"
	"time"

	"github.com/a-h/templ"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// What is recorded of a control: a test of it (createControlTest), its
// date, result and a note of the evidence seen, the tester the person;
// its owner's sign-off for a period (createControlSignOff) with a
// conclusion and a comment, and the withdrawal of the latest that stands
// (withdrawControlSignOff, with a reason); and its retirement
// (retireControl). Tests, sign-offs and withdrawals are x-agent:false:
// human-only, each hidden by its own permission (grc.control.test,
// grc.control.sign_off). Only the owner the control names signs off: the
// API decides it (grc.not_control_owner) and the page says it, never
// pre-empts it.

// grcControlPeriodForm is a sign-off's period as the contract has it: a
// year, a month or a quarter.
var grcControlPeriodForm = regexp.MustCompile(`^[0-9]{4}(-(0[1-9]|1[0-2])|-Q[1-4])?$`)

// The fields of a test and of a sign-off, with the API's name of each,
// and of a withdrawal.
var (
	grcControlTestFields = []supplierField{
		{name: ui.FieldGrcControlTestedOn, api: "tested_on", required: true, date: true},
		{name: ui.FieldGrcControlResult, api: "result", required: true, max: 20},
		{name: ui.FieldGrcControlNote, api: "note", required: true, max: 2000},
	}
	grcControlSignOffFields = []supplierField{
		{name: ui.FieldGrcControlPeriod, api: "period", required: true, max: 7, shape: grcControlPeriodForm},
		{name: ui.FieldGrcControlConclude, api: "conclusion", required: true, max: 40},
		{name: ui.FieldGrcControlComment, api: "comment", required: true, max: 2000},
	}
	grcControlWithdrawFields = []supplierField{{name: ui.FieldGrcControlReason, api: "reason", required: true, max: 1000}}
)

// grcControlRecordMay reads the person and the control for a form that
// takes the permission; ok is false when the answer is written: the
// form's page barred draws for a person without it (403, the control not
// read), the control not found or refused.
func (s *Server) grcControlRecordMay(w http.ResponseWriter, r *http.Request, p *person, permission string,
	barred func(ui.Shell) templ.Component) (me, gen.Control, bool) {
	id, ok := s.grcControlID(w, r)
	if !ok {
		return me{}, gen.Control{}, false
	}
	m, ok := s.grcControlMay(w, r, p, permission, barred)
	if !ok {
		return m, gen.Control{}, false
	}
	c, _, ok := s.readGrcControl(w, r, p, m, id)
	return m, c, ok
}

// grcControlTestMay is grcControlRecordMay for a test's form.
func (s *Server) grcControlTestMay(w http.ResponseWriter, r *http.Request, p *person) (me, gen.Control, bool) {
	return s.grcControlRecordMay(w, r, p, permGrcControlTest, func(sh ui.Shell) templ.Component {
		return ui.GrcControlTestPage(sh, ui.GrcControlTestForm{Barred: true})
	})
}

// grcControlTestNew is the form of a test of the control, dated today.
func (s *Server) grcControlTestNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, c, ok := s.grcControlTestMay(w, r, p)
	if !ok {
		return
	}
	d := supplierDraft{values: map[string]string{ui.FieldGrcControlTestedOn: s.grcControlToday().Format(time.DateOnly)}}
	s.showGrcControlTest(w, r, p, m, http.StatusOK, c, uuid.NewString(), d)
}

// showGrcControlTest renders a test's form with status, holding what was
// typed, what is wrong with it and the key it is sent with.
func (s *Server) showGrcControlTest(w http.ResponseWriter, r *http.Request, p *person, m me, status int, c gen.Control, key string, d supplierDraft) {
	f := ui.GrcControlTestForm{ID: c.ID.String(), Code: c.Code, Objective: c.Objective, CSRF: p.CSRF, Key: key, Values: d.values, Errors: d.errs,
		Refusal: d.refusal}
	s.render(w, r, status, ui.GrcControlTestPage(s.page(i18n.GrcControlTestTitle, ui.GrcControlsPath, p, m), f))
}

// grcControlTestSend records the test: done, the person goes to the
// control's page; not valid or refused, the form says why and keeps what
// was typed.
func (s *Server) grcControlTestSend(w http.ResponseWriter, r *http.Request, p *person) {
	id, ok := s.grcControlID(w, r)
	if !ok {
		return
	}
	key, ok := s.formKey(w, r, ui.GrcControlPath(id.String()), i18n.GrcControlBack)
	if !ok {
		return
	}
	m, c, ok := s.grcControlTestMay(w, r, p)
	if !ok {
		return
	}
	d := readPartnerDraft(r.PostForm, grcControlTestFields)
	d.check()
	if !d.valid() {
		s.showGrcControlTest(w, r, p, m, http.StatusUnprocessableEntity, c, key, d)
		return
	}
	v := d.values
	res, err := s.API.CreateControlTest(r.Context(), &gen.ControlTestCreate{TestedOn: dayOf(v[ui.FieldGrcControlTestedOn]).Value,
		Result: v[ui.FieldGrcControlResult], Note: v[ui.FieldGrcControlNote]}, gen.CreateControlTestParams{ID: id, IdempotencyKey: key})
	if _, ok := res.(*gen.ControlTestHeaders); ok {
		http.Redirect(w, r, ui.GrcControlPath(id.String())+"?"+ui.FieldGrcControlDone+"=tested", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createControlTest", res, err); show {
		d.refused(prob)
		d.refusal = explainIn(i18n.GrcControlProblems, i18n.GrcControlTestRefused, prob, m)
		s.showGrcControlTest(w, r, p, m, int(prob.Status), c, keptOrNew(""), d)
	}
}

// grcControlSignOffMay is grcControlRecordMay for a sign-off's form.
func (s *Server) grcControlSignOffMay(w http.ResponseWriter, r *http.Request, p *person) (me, gen.Control, bool) {
	return s.grcControlRecordMay(w, r, p, permGrcControlSignOff, func(sh ui.Shell) templ.Component {
		return ui.GrcControlSignOffPage(sh, ui.GrcControlSignOffForm{Barred: true})
	})
}

// grcControlSignOffNew is the form of a sign-off of the control for its
// current period.
func (s *Server) grcControlSignOffNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, c, ok := s.grcControlSignOffMay(w, r, p)
	if !ok {
		return
	}
	d := supplierDraft{values: map[string]string{ui.FieldGrcControlPeriod: c.CurrentPeriod}}
	s.showGrcControlSignOff(w, r, p, m, http.StatusOK, c, uuid.NewString(), d)
}

// showGrcControlSignOff renders a sign-off's form with status, holding
// what was typed, what is wrong with it and the key it is sent with.
func (s *Server) showGrcControlSignOff(w http.ResponseWriter, r *http.Request, p *person, m me, status int, c gen.Control, key string,
	d supplierDraft) {
	f := ui.GrcControlSignOffForm{ID: c.ID.String(), Code: c.Code, Objective: c.Objective, Period: c.CurrentPeriod,
		Owner: ui.Name{Text: c.OwnerName}, CSRF: p.CSRF, Key: key, Values: d.values, Errors: d.errs, Refusal: d.refusal}
	s.render(w, r, status, ui.GrcControlSignOffPage(s.page(i18n.GrcControlSignOffTitle, ui.GrcControlsPath, p, m), f))
}

// grcControlSignOffSend signs the control off: done, the person goes to
// its page; not valid or refused (by anyone but its owner, a period not
// of its frequency's form or not yet started, one signed off already),
// the form says why and keeps what was typed.
func (s *Server) grcControlSignOffSend(w http.ResponseWriter, r *http.Request, p *person) {
	id, ok := s.grcControlID(w, r)
	if !ok {
		return
	}
	key, ok := s.formKey(w, r, ui.GrcControlPath(id.String()), i18n.GrcControlBack)
	if !ok {
		return
	}
	m, c, ok := s.grcControlSignOffMay(w, r, p)
	if !ok {
		return
	}
	d := readPartnerDraft(r.PostForm, grcControlSignOffFields)
	d.check()
	if !d.valid() {
		s.showGrcControlSignOff(w, r, p, m, http.StatusUnprocessableEntity, c, key, d)
		return
	}
	v := d.values
	res, err := s.API.CreateControlSignOff(r.Context(), &gen.ControlSignOffCreate{Period: v[ui.FieldGrcControlPeriod],
		Conclusion: v[ui.FieldGrcControlConclude], Comment: v[ui.FieldGrcControlComment]},
		gen.CreateControlSignOffParams{ID: id, IdempotencyKey: key})
	if _, ok := res.(*gen.ControlSignOffHeaders); ok {
		http.Redirect(w, r, ui.GrcControlPath(id.String())+"?"+ui.FieldGrcControlDone+"=signed", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createControlSignOff", res, err); show {
		d.refused(prob)
		d.refusal = explainIn(i18n.GrcControlProblems, i18n.GrcControlSignOffRefused, prob, m)
		s.showGrcControlSignOff(w, r, p, m, int(prob.Status), c, keptOrNew(""), d)
	}
}

// grcControlWithdraw withdraws the sign-off at the version the page was
// drawn with, with the reason typed: done, the page says so; the reason
// missing, or the withdrawal refused, the page is drawn again with why
// and the reason typed.
func (s *Server) grcControlWithdraw(w http.ResponseWriter, r *http.Request, p *person) {
	id, ok := s.grcControlID(w, r)
	if !ok {
		return
	}
	signOff, err := uuid.Parse(r.PathValue("signoff"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, ui.GrcControlPath(id.String()), i18n.GrcControlBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	d := readPartnerDraft(r.PostForm, grcControlWithdrawFields)
	d.check()
	reason := d.values[ui.FieldGrcControlReason]
	if !d.valid() {
		s.showGrcControl(w, r, p, m, id, http.StatusUnprocessableEntity, grcControlShown{reason: reason, key: key,
			reasonErr: d.errs[ui.FieldGrcControlReason]})
		return
	}
	res, err := s.API.WithdrawControlSignOff(r.Context(), &gen.ControlSignOffWithdrawal{Reason: reason},
		gen.WithdrawControlSignOffParams{ID: id, SignOffID: signOff, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.ControlSignOffHeaders); ok {
		http.Redirect(w, r, ui.GrcControlPath(id.String())+"?"+ui.FieldGrcControlDone+"=withdrawn", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "withdrawControlSignOff", res, err); show {
		d.refused(prob)
		s.showGrcControl(w, r, p, m, id, int(prob.Status), grcControlShown{reason: reason, reasonErr: d.errs[ui.FieldGrcControlReason],
			refusal: explainIn(i18n.GrcControlProblems, i18n.GrcControlWithdrawRefused, prob, m)})
	}
}

// grcControlRetire retires the control at the ETag the page was drawn
// with: done, the page says so; refused, the page is drawn again with
// why.
func (s *Server) grcControlRetire(w http.ResponseWriter, r *http.Request, p *person) {
	id, ok := s.grcControlID(w, r)
	if !ok {
		return
	}
	ifMatch, key, ok := s.formFields(w, r, ui.GrcControlPath(id.String()), i18n.GrcControlBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.RetireControl(r.Context(), gen.RetireControlParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.UpdateControlOKHeaders); ok {
		http.Redirect(w, r, ui.GrcControlPath(id.String())+"?"+ui.FieldGrcControlDone+"=retired", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "retireControl", res, err); show {
		s.showGrcControl(w, r, p, m, id, int(prob.Status), grcControlShown{refusal: explainIn(i18n.GrcControlProblems, i18n.GrcControlRetireRefused,
			prob, m)})
	}
}
