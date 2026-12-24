package web

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A year close's page (ADR-0060 §8) reads the close alone, which names
// its company, ledgers, tasks and people: with getCurrentPrincipal two
// calls (ADR-0052 §10).
//
// The actions on it: complete an open manual task with an optional note,
// run a check task's check, reopen a done task with a reason, and sign
// the close off with an optional note. Each is a real form with the
// close's ETag as If-Match and the form's own idempotency key. Done, the
// page says so; refused, it is rendered again, fresh from the API, with
// the refusal and what was typed. What is offered is advisory (ADR-0052
// §7): the API decides each call, and who completed a task may be
// refused the sign-off.

// The task kinds and statuses the catalog names.
var (
	yearTaskKinds    = map[string]i18n.Key{"manual": i18n.YearEndKindManual, "check": i18n.YearEndKindCheck}
	yearTaskStatuses = map[string]i18n.Key{"open": i18n.YearEndTaskOpen, "done": i18n.YearEndTaskDone}
)

// The notices of what was just done, by the verb's.
var (
	yearEndDoneOf = map[string]string{ui.YearTaskComplete: "completed", ui.YearTaskCheck: "checked", ui.YearTaskReopen: "reopened"}
	yearEndDone   = map[string]i18n.Key{"created": i18n.YearEndDoneCreated, "completed": i18n.YearEndDoneCompleted, "checked": i18n.YearEndDoneChecked,
		"reopened": i18n.YearEndDoneReopened, "signed-off": i18n.YearEndDoneSignedOff, "assigned": i18n.ClosingDoneAssigned}
)

// yearTaskCode is a task's code as the contract's path parameter takes it.
var yearTaskCode = regexp.MustCompile(`^[A-Z0-9_]{1,30}$`)

// yearEndSignOffForm is the id of the sign-off's form; a task's is
// yearTaskFormID.
const yearEndSignOffForm = "year-end-sign-off"

// yearTaskFormID is the id of a task's form of the verb.
func yearTaskFormID(code, verb string) string { return "task-" + code + "-" + verb }

// yearEndText is what the person sent in a year close's form that the API
// refused or that was not valid: the form, its note or reason and its
// error.
type yearEndText struct {
	form, text string
	textErr    i18n.Key
	assign     *yearAssigned // a task's assignment sent
}

// yearClose is a year close's page.
func (s *Server) yearClose(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showYearClose(w, r, p, m, id, http.StatusOK, yearEndText{}, nil)
}

// yearEndRefused answers a year-end document's read that the API
// refused: not found, or the refusal on a page of its own under the list
// it leads back to.
func (s *Server) yearEndRefused(w http.ResponseWriter, r *http.Request, p *person, m me, operation string, res any, err error, heading i18n.Key,
	back string, backText i18n.Key) {
	prob, show := s.refusal(w, r, p, operation, res, err)
	switch {
	case !show:
	case prob.Status == http.StatusNotFound:
		s.notFound(w, r)
	default:
		s.render(w, r, int(prob.Status), ui.RefusalScreen(s.page(heading, ui.YearEndPath, p, m), heading, back, backText,
			*explainIn(i18n.YearEndProblems, heading, prob, m)))
	}
}

// showYearClose reads the close and renders its page with status: the
// forms fresh (the close's current ETag, new idempotency keys) holding
// what the person typed, and the API's refusal of what they asked.
func (s *Server) showYearClose(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, t yearEndText, refused *ui.Refusal) {
	res, err := s.API.GetYearClose(r.Context(), gen.GetYearCloseParams{ID: id})
	got, ok := res.(*gen.GetYearCloseOKHeaders)
	if !ok {
		s.yearEndRefused(w, r, p, m, "getYearClose", res, err, i18n.YearEndCloseRefusedTitle, ui.YearEndPath, i18n.YearEndBack)
		return
	}
	yc, tag := got.Response, got.ETag.Or(etag.Format(got.Response.Version))
	yp := ui.YearClosePage{CompanyCode: yc.CompanyCode, Company: yc.CompanyName, Year: yc.FiscalYear, YearEnd: yc.YearEnd,
		Status: labelOf(yearCloseStatuses, yc.Status), Done: yc.TasksDone, Total: yc.TasksTotal, Overdue: yc.TasksOverdue, ReadDate: yc.ReadDate,
		TimeZone: yc.TimeZone, SignedOffBy: yc.SignedOffByName.Or(""), Ledgers: yearEndLedgers(yc.Ledgers, m), SignOffs: yearEndSignOffs(yc.SignOffs),
		DoneNotice: yearEndDone[r.URL.Query().Get("done")], Refusal: refused, Audit: auditLink(m, yc.ID)}
	if at, ok := yc.SignedOffAt.Get(); ok {
		yp.SignedOffAt = &at
	}
	if m.may(permReadEntries) {
		yp.CarryForwards = ui.CarryForwardsFor(url.Values{ui.FieldCompany: {yc.LegalEntityID.String()}, ui.FieldYear: {yearEndYear(yc.FiscalYear)}})
	}
	form := func(formID, verb, action string, hidden string) ui.YearEndForm {
		f := ui.YearEndForm{ID: formID, Verb: verb, Action: action, Task: hidden, CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
		if t.form == formID {
			f.Text, f.TextError = t.text, t.textErr
		}
		return f
	}
	locked := yearEndLocked(yc)
	manage := m.may(permYearEndManage) && !locked
	if manage {
		yp.Assign = s.yearAssign(r.Context(), p, m, yc, tag, t.assign)
	}
	for _, task := range yc.Tasks {
		tv := yearEndTask(task)
		for _, verb := range yearTaskVerbs(task, manage) {
			tv.Actions = append(tv.Actions, form(yearTaskFormID(task.Code, verb), verb, yearClosePath(id)+"/"+verb, task.Code))
		}
		yp.Tasks = append(yp.Tasks, tv)
	}
	// The sign-off locks periods, so it needs that permission besides its
	// own (x-also-permissions).
	sign := m.may(permYearEndSignOff) && m.may(permLockPeriods)
	switch {
	case locked:
		yp.Why = i18n.YearEndWhySignedOff
	case sign:
		yp.SignOff = new(form(yearEndSignOffForm, ui.YearEndSignOff, yearClosePath(id)+"/"+ui.YearEndSignOff, ""))
	case !manage:
		yp.Why = i18n.YearEndWhyNotYours
	}
	s.render(w, r, status, ui.YearClose(s.page(i18n.YearEndCloseTitle, ui.YearEndPath, p, m), yp))
}

// yearEndLocked reports whether the close is signed off with every
// period of the year locked in its ledgers: the API then refuses every
// change of it (closing.close_signed_off); once a period was unlocked it
// takes them again, and a second sign-off.
func yearEndLocked(yc gen.YearClose) bool {
	if yc.Status != "signed_off" {
		return false
	}
	for _, l := range yc.Ledgers {
		for _, fp := range l.Periods {
			if fp.Status != "locked" {
				return false
			}
		}
	}
	return true
}

// yearTaskVerbs are the actions the page offers on a task as it stands,
// for a person who may manage the close: an open manual task is
// completed and a check task's check is run (again, to refresh it),
// unless a task it waits for is open; a done task is reopened.
func yearTaskVerbs(task gen.YearCloseTask, manage bool) []string {
	if !manage {
		return nil
	}
	var verbs []string
	waits := len(task.BlockedBy) > 0
	switch {
	case task.Kind == "manual" && task.Status == "open" && !waits:
		verbs = append(verbs, ui.YearTaskComplete)
	case task.Kind == "check" && (task.Status == "open" || task.Status == "done") && !waits:
		verbs = append(verbs, ui.YearTaskCheck)
	}
	if task.Status == "done" {
		verbs = append(verbs, ui.YearTaskReopen)
	}
	return verbs
}

// yearEndTask is a task as the API names it, with what its check last
// found.
func yearEndTask(task gen.YearCloseTask) ui.YearEndTask {
	tv := ui.YearEndTask{Code: task.Code, Seq: task.Seq, Name: task.Name, Kind: labelOf(yearTaskKinds, task.Kind), DueOn: task.DueOn,
		Status: labelOf(yearTaskStatuses, task.Status), Overdue: task.Overdue, BlockedBy: task.BlockedBy, Assignee: task.AssigneeName.Or(""),
		CompletedBy: task.CompletedByName.Or(""), Note: task.Note.Or("")}
	if at, ok := task.CompletedAt.Get(); ok {
		tv.CompletedAt = &at
	}
	if res, ok := task.CheckResult.Get(); ok {
		tv.Result = &ui.YearEndCheck{Passed: res.Passed, At: res.CheckedAt, By: res.CheckedByName, Summary: res.Summary}
	}
	return tv
}

// yearEndLedgers are the ledgers the close covers with their periods of
// the year, each linked to its page for a person who may read periods.
func yearEndLedgers(ledgers []gen.YearCloseLedger, m me) []ui.YearEndLedger {
	out := make([]ui.YearEndLedger, 0, len(ledgers))
	for _, l := range ledgers {
		lv := ui.YearEndLedger{Ledger: l.LedgerCode + " " + l.LedgerName, Leading: l.IsLeading}
		for _, fp := range l.Periods {
			pv := ui.YearEndPeriod{Period: fp.Period, Special: fp.IsSpecial, Status: labelOf(periodStatuses, fp.Status)}
			if m.may(permReadPeriods) {
				pv.Path = periodPath(fp.FiscalPeriodID)
			}
			lv.Periods = append(lv.Periods, pv)
		}
		out = append(out, lv)
	}
	return out
}

// yearEndSignOffs are the close's sign-offs, oldest first.
func yearEndSignOffs(signOffs []gen.YearCloseSignOff) []ui.YearEndSignOffRow {
	out := make([]ui.YearEndSignOffRow, 0, len(signOffs))
	for _, so := range signOffs {
		out = append(out, ui.YearEndSignOffRow{By: so.SignedByName, At: so.SignedAt, Note: so.Note.Or("")})
	}
	return out
}

// yearEndForm reads what a year close's form sent: the close, the
// close's ETag and the form's key, and the person. ok is false when the
// answer is already written.
func (s *Server) yearEndForm(w http.ResponseWriter, r *http.Request, p *person) (id uuid.UUID, ifMatch, key string, m me, ok bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return uuid.Nil, "", "", me{}, false
	}
	if ifMatch, key, ok = s.formFields(w, r, yearClosePath(id), i18n.YearEndCloseBack); !ok {
		return uuid.Nil, "", "", me{}, false
	}
	m, ok = s.whoami(w, r, p)
	return id, ifMatch, key, m, ok
}

// actYearTask takes the action verb on a task of the year close, which
// the form names by its code.
func (s *Server) actYearTask(verb string) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		id, ifMatch, key, m, ok := s.yearEndForm(w, r, p)
		if !ok {
			return
		}
		code := r.PostForm.Get(ui.FieldYearTask)
		if !yearTaskCode.MatchString(code) {
			// Not the page's form: nothing to keep or explain.
			s.render(w, r, http.StatusBadRequest, ui.Problem(s.chrome(r, i18n.RefusedTitle), i18n.RefusedTitle, i18n.ProblemInvoiceBody, yearClosePath(id),
				i18n.YearEndCloseBack))
			return
		}
		t := yearEndText{form: yearTaskFormID(code, verb), text: strings.TrimSpace(r.PostForm.Get(ui.FieldComment))}
		if t.textErr = reasonError(t.text, ui.YearEndRequires(verb)); t.textErr != "" {
			s.showYearClose(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil)
			return
		}
		res, err := s.sendYearTask(r.Context(), verb, id, code, ifMatch, key, t.text)
		if _, ok := res.(*gen.YearCloseTaskHeaders); ok {
			http.Redirect(w, r, yearClosePath(id)+"?done="+yearEndDoneOf[verb], http.StatusSeeOther)
			return
		}
		if prob, show := s.refusal(w, r, p, yearTaskOps[verb].ID, res, err); show {
			s.showYearClose(w, r, p, m, id, int(prob.Status), t, explainIn(i18n.YearEndProblems, i18n.YearEndActionRefusedTitle, prob, m))
		}
	}
}

// sendYearTask calls the verb's operation: the completion with its note,
// if one was typed, the reopening with its reason.
func (s *Server) sendYearTask(ctx context.Context, verb string, id uuid.UUID, code, ifMatch, key, text string) (any, error) {
	switch verb {
	case ui.YearTaskComplete:
		var body gen.OptCloseTaskComplete
		if text != "" {
			body = gen.NewOptCloseTaskComplete(gen.CloseTaskComplete{Note: gen.NewOptString(text)})
		}
		return s.API.CompleteYearCloseTask(ctx, body, gen.CompleteYearCloseTaskParams{ID: id, Code: code, IfMatch: ifMatch, IdempotencyKey: key})
	case ui.YearTaskCheck:
		return s.API.CheckYearCloseTask(ctx, gen.CheckYearCloseTaskParams{ID: id, Code: code, IfMatch: ifMatch, IdempotencyKey: key})
	default: // ui.YearTaskReopen: the routes are the verbs of yearTaskOps
		return s.API.ReopenYearCloseTask(ctx, &gen.ReasonInput{Reason: text}, gen.ReopenYearCloseTaskParams{ID: id, Code: code, IfMatch: ifMatch,
			IdempotencyKey: key})
	}
}

// signOffYearClose signs the year close off (signOffYearClose, people
// only) with the note, if one was typed.
func (s *Server) signOffYearClose(w http.ResponseWriter, r *http.Request, p *person) {
	id, ifMatch, key, m, ok := s.yearEndForm(w, r, p)
	if !ok {
		return
	}
	t := yearEndText{form: yearEndSignOffForm, text: strings.TrimSpace(r.PostForm.Get(ui.FieldComment))}
	if t.textErr = reasonError(t.text, false); t.textErr != "" {
		s.showYearClose(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil)
		return
	}
	var body gen.OptPeriodCloseSignOffInput
	if t.text != "" {
		body = gen.NewOptPeriodCloseSignOffInput(gen.PeriodCloseSignOffInput{Note: gen.NewOptString(t.text)})
	}
	res, err := s.API.SignOffYearClose(r.Context(), body, gen.SignOffYearCloseParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.YearCloseSignOffHeaders); ok {
		http.Redirect(w, r, yearClosePath(id)+"?done=signed-off", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "signOffYearClose", res, err); show {
		s.showYearClose(w, r, p, m, id, int(prob.Status), t, explainIn(i18n.YearEndProblems, i18n.YearEndActionRefusedTitle, prob, m))
	}
}
