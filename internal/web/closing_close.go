package web

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A close's page (ADR-0058 §6-§7) reads the close alone: with
// getCurrentPrincipal two calls (ADR-0052 §10), since the API names the
// company, the ledgers, the assignees and who completed or signed. The
// page is about one task at a time, the one its address names (?task=)
// or, without one, the first open task nothing blocks: that task's facts,
// its check's latest result and the person's decisions on it. Each
// decision (complete, run the check, reopen, sign off) is a real form with
// the close's ETag as If-Match and its own idempotency key. Done, the
// page says so; refused, it is rendered again, fresh from the API, with
// the refusal and what was typed. Its variances are a page of their own.

// taskCode is a task's code as the contract writes it.
var taskCode = regexp.MustCompile(`^[A-Z0-9_]{1,30}$`)

// variancePattern is a variance basis as the contract writes it (an open
// enumeration); defaultBasis the one a report without one compares with.
var variancePattern = regexp.MustCompile(`^[a-z_]{1,32}$`)

const defaultBasis = "prior_period"

// The checks, the bases and the notices of what was just done, by the
// API's value and the redirect's.
var (
	closeChecks = map[string]i18n.Key{"no_parked_entries": i18n.ClosingCheckNoParked, "revaluation_posted": i18n.ClosingCheckRevaluation,
		"variances_explained": i18n.ClosingCheckVariances, "depreciation_posted": i18n.ClosingCheckDepreciation,
		"accruals_decided": i18n.ClosingCheckAccrualsDecided, "accruals_reversed": i18n.ClosingCheckAccrualsReversed,
		"depreciation_year_posted": i18n.ClosingCheckDepreciationYear, "carry_forward_current": i18n.ClosingCheckCarryForward,
		"internal_orders_settled": i18n.ClosingCheckOrdersSettled}
	varianceBases = map[string]i18n.Key{"prior_period": i18n.ClosingBasisPriorPeriod, "prior_year": i18n.ClosingBasisPriorYear, "plan": i18n.ClosingBasisPlan}
	closeDone     = map[string]i18n.Key{"started": i18n.ClosingDoneStarted, "completed": i18n.ClosingDoneCompleted, "passed": i18n.ClosingDonePassed,
		"failed": i18n.ClosingDoneFailed, "reopened": i18n.ClosingDoneReopened, "signed": i18n.ClosingDoneSignedOff, "assigned": i18n.ClosingDoneAssigned}
)

// variancesPath is a close's variance report.
func variancesPath(id uuid.UUID) string { return closePath(id) + ui.VariancesSuffix }

// closeTyped is what the person sent in a form of a close's page that the
// API refused or that was not valid: the verb, the task, its text and
// the text's error.
type closeTyped struct {
	verb, task, text string
	textErr          i18n.Key
	assignee         string // the person a task's assignment chose
	assigneeErr      i18n.Key
}

// periodClose is a close's page.
func (s *Server) periodClose(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showClose(w, r, p, m, id, http.StatusOK, closeTyped{task: r.URL.Query().Get(ui.FieldTask)}, nil)
}

// readClose reads the close (getPeriodClose) and its ETag. ok is false
// when the answer is already written: not found, or the refusal on a page
// of its own.
func (s *Server) readClose(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID) (gen.PeriodClose, string, bool) {
	res, err := s.API.GetPeriodClose(r.Context(), gen.GetPeriodCloseParams{ID: id})
	if got, ok := res.(*gen.GetPeriodCloseOKHeaders); ok {
		return got.Response, got.ETag.Or(etag.Format(got.Response.Version)), true
	}
	s.unread(w, r, p, m, unreadable{op: "getPeriodClose", res: res, err: err, title: i18n.ClosingCloseTitle, nav: ui.ClosingPath,
		heading: i18n.ClosingCloseRefusedTitle, backText: i18n.ClosingBack})
	return gen.PeriodClose{}, "", false
}

// unreadable is a document of the cockpit the API did not give: the
// operation and its answer, and the page that says so, with the list
// (nav) to go back to.
type unreadable struct {
	op             string
	res            any
	err            error
	title, heading i18n.Key
	nav            string
	backText       i18n.Key
}

// unread writes the answer for a document the API did not give: not
// found, or its refusal on a page of its own (an API that cannot answer
// is refusal's).
func (s *Server) unread(w http.ResponseWriter, r *http.Request, p *person, m me, u unreadable) {
	prob, show := s.refusal(w, r, p, u.op, u.res, u.err)
	if !show {
		return
	}
	if prob.Status == http.StatusNotFound {
		s.notFound(w, r)
		return
	}
	s.render(w, r, int(prob.Status), ui.RefusalScreen(s.page(u.title, u.nav, p, m), u.heading, u.nav, u.backText,
		*explainIn(i18n.ClosingProblems, u.heading, prob, m)))
}

// showClose reads the close and renders its page with status: the forms
// fresh (the close's current ETag, new idempotency keys) holding what the
// person typed, and the API's refusal of what they asked.
func (s *Server) showClose(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, t closeTyped, refused *ui.Refusal) {
	pc, tag, ok := s.readClose(w, r, p, m, id)
	if !ok {
		return
	}
	done := r.URL.Query().Get("done")
	cp := ui.ClosePage{Header: closeHeader(pc, false), Ledgers: closeLedgers(pc.Ledgers, m), SignOffs: signOffs(pc.SignOffs),
		Accruals: ui.AccrualsFor(url.Values{ui.FieldClose: {id.String()}}), Audit: auditLink(m, pc.ID), Done: closeDone[done], Failed: done == "failed",
		Refusal: refused}
	f := closeForms{p: p, m: m, id: id, tag: tag, typed: t, locked: closeLocked(pc), allDone: pc.TasksOpen == 0}
	chosen := ""
	if task := chosenTask(pc.Tasks, t.task); task != nil {
		chosen = task.Code
		detail := taskDetail(*task, m)
		detail.Forms, detail.Why = f.task(*task)
		detail.Assign = s.closeAssign(r.Context(), f, *task)
		cp.Task = &detail
	}
	cp.Tasks = taskRows(pc.Tasks, chosen)
	cp.SignOff, cp.Why = f.signOff()
	s.render(w, r, status, ui.CloseCockpit(s.page(i18n.ClosingCloseTitle, ui.ClosingPath, p, m), cp))
}

// closeHeader is a close's summary with its pages as tabs, the variances
// current on their page.
func closeHeader(pc gen.PeriodClose, variances bool) ui.CloseHeader {
	return ui.CloseHeader{Year: pc.FiscalYear, Period: pc.FiscalPeriod, Company: pc.CompanyName, Status: labelOf(closeStatuses, pc.Status),
		PeriodEnd: pc.PeriodEnd, ReadDate: pc.ReadDate, TimeZone: pc.TimeZone, Total: pc.TasksTotal, Done: pc.TasksDone, Overdue: pc.TasksOverdue,
		Tabs: []ui.StatusTab{{Label: i18n.ClosingTabTasks, Path: closePath(pc.ID), Current: !variances},
			{Label: i18n.ClosingTabVariances, Path: variancesPath(pc.ID), Current: variances},
			{Label: i18n.ClosingTabComments, Path: commentsPath(pc.ID)}}}
}

// closeLocked reports whether nothing of the close changes any more: it
// is signed off and every covered period is locked (the API refuses a
// change with closing.close_signed_off until one is unlocked).
func closeLocked(pc gen.PeriodClose) bool {
	return pc.Status == "signed_off" && !slices.ContainsFunc(pc.Ledgers, func(l gen.CloseLedger) bool { return l.PeriodStatus != "locked" })
}

// closeLedgers are the ledgers the close covers, each with its period's
// status now and, for a person who may read periods, the period's page.
func closeLedgers(ledgers []gen.CloseLedger, m me) []ui.CloseLedger {
	out := make([]ui.CloseLedger, 0, len(ledgers))
	for _, l := range ledgers {
		row := ui.CloseLedger{Name: l.LedgerCode + " " + l.LedgerName, Leading: l.IsLeading, Status: labelOf(periodStatuses, l.PeriodStatus)}
		if m.may(permReadPeriods) {
			row.Path = periodPath(l.FiscalPeriodID)
		}
		out = append(out, row)
	}
	return out
}

// signOffs are the close's sign-offs as recorded, each with the ledgers
// whose periods it locked.
func signOffs(recorded []gen.PeriodCloseSignOff) []ui.SignOffView {
	out := make([]ui.SignOffView, 0, len(recorded))
	for _, so := range recorded {
		v := ui.SignOffView{By: so.SignedByName, At: so.SignedAt, Note: so.Note.Or("")}
		for _, l := range so.Ledgers {
			if l.Locked {
				v.Locked = append(v.Locked, l.LedgerCode)
			}
		}
		out = append(out, v)
	}
	return out
}

// chosenTask is the task the page is about: the one named, or without a
// name the first open task nothing blocks; nil when there is none.
func chosenTask(tasks []gen.CloseTask, code string) *gen.CloseTask {
	for i, k := range tasks {
		if k.Code == code || (code == "" && k.Status == "open" && len(k.BlockedBy) == 0) {
			return &tasks[i]
		}
	}
	return nil
}

// taskDetail is a task as its part of the page shows it, with its
// check's latest result.
func taskDetail(k gen.CloseTask, m me) ui.TaskDetail {
	d := ui.TaskDetail{Code: k.Code, Name: k.Name, Kind: labelOf(taskKinds, k.Kind), Due: k.DueOn, Status: labelOf(taskStatuses, k.Status),
		Overdue: k.Overdue, DependsOn: k.DependsOn, BlockedBy: k.BlockedBy, Assignee: k.AssigneeName.Or(""), CompletedBy: k.CompletedByName.Or(""),
		Note: k.Note.Or("")}
	if check, ok := k.Check.Get(); ok {
		label := labelOf(closeChecks, check)
		d.Check = &label
	}
	if at, ok := k.CompletedAt.Get(); ok {
		d.CompletedAt = &at
	}
	if res, ok := k.CheckResult.Get(); ok {
		d.Result = checkResult(res, k.CloseID, m)
	}
	return d
}

// closeForms is what the forms of a close's page are built from: the
// person and what they may, the close's ETag, what they typed, whether
// the close no longer changes and whether every task is done.
type closeForms struct {
	p       *person
	m       me
	id      uuid.UUID
	tag     string
	typed   closeTyped
	locked  bool
	allDone bool
}

// task are the person's decisions on the task in its status (advisory,
// ADR-0052 §7: the API decides each call), or why there are none: an
// open manual task is completed, an open check task's check run, a done
// task reopened and a done check's check run again. The first is the
// page's primary action while a task is open.
func (f closeForms) task(k gen.CloseTask) ([]ui.TaskForm, i18n.Key) {
	var verbs []string
	switch {
	case k.Status == "open" && k.Kind == "manual":
		verbs = []string{ui.TaskComplete}
	case k.Status == "open" && k.Kind == "check":
		verbs = []string{ui.TaskCheck}
	case k.Status == "done" && k.Kind == "check":
		verbs = []string{ui.TaskCheck, ui.TaskReopen}
	case k.Status == "done":
		verbs = []string{ui.TaskReopen}
	}
	switch {
	case len(verbs) == 0:
		return nil, ""
	case f.locked:
		return nil, i18n.ClosingTaskLockedWhy
	case !f.m.may(permManageCloses):
		return nil, i18n.ClosingTaskNotYours
	case k.Status == "open" && len(k.BlockedBy) > 0:
		return nil, i18n.ClosingTaskBlockedWhy
	}
	out := make([]ui.TaskForm, 0, len(verbs))
	for i, verb := range verbs {
		form := ui.TaskForm{Verb: verb, Action: closePath(f.id) + "/" + verb, CSRF: f.p.CSRF, ETag: f.tag, Key: uuid.NewString(), Task: k.Code,
			Primary: i == 0 && !f.allDone}
		if f.typed.verb == verb {
			form.Text, form.TextError = f.typed.text, f.typed.textErr
		}
		out = append(out, form)
	}
	return out, ""
}

// signOff is the close's sign-off for a person who may sign closes off,
// or why it is not offered; neither once the close no longer changes. It
// is the page's primary action once every task is done.
func (f closeForms) signOff() (*ui.SignOffForm, i18n.Key) {
	switch {
	case f.locked:
		return nil, ""
	case !f.m.may(permSignOffCloses):
		return nil, i18n.ClosingSignOffNotYours
	}
	form := &ui.SignOffForm{Action: closePath(f.id) + "/" + ui.CloseSignOff, CSRF: f.p.CSRF, ETag: f.tag, Key: uuid.NewString(), Primary: f.allDone}
	if f.typed.verb == ui.CloseSignOff {
		form.Text, form.TextError = f.typed.text, f.typed.textErr
	}
	return form, ""
}

// decideClose takes the decision verb on the close or, for a task's
// verb, on the task the form names.
func (s *Server) decideClose(verb string) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			s.notFound(w, r)
			return
		}
		ifMatch, key, ok := s.formFields(w, r, closePath(id), i18n.ClosingCloseBack)
		if !ok {
			return
		}
		t := closeTyped{verb: verb, task: r.PostForm.Get(ui.FieldTask), text: r.PostForm.Get(ui.FieldComment)}
		if verb != ui.CloseSignOff && !taskCode.MatchString(t.task) {
			s.notTheForm(w, r, closePath(id), i18n.ClosingCloseBack)
			return
		}
		m, ok := s.whoami(w, r, p)
		if !ok {
			return
		}
		_, required := ui.TaskTakesText(verb)
		if t.textErr = reasonError(t.text, required); t.textErr != "" {
			s.showClose(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil)
			return
		}
		res, err := s.sendClose(r.Context(), id, ifMatch, key, t)
		if done := closeDoneOf(verb, res); done != "" {
			http.Redirect(w, r, closePath(id)+"?"+url.Values{"done": {done}, ui.FieldTask: {t.task}}.Encode(), http.StatusSeeOther)
			return
		}
		if prob, show := s.refusal(w, r, p, closeOps[verb].ID, res, err); show {
			s.showClose(w, r, p, m, id, int(prob.Status), t, explainIn(i18n.ClosingProblems, i18n.ClosingActionRefusedTitle, prob, m))
		}
	}
}

// closeDoneOf is the notice of a decision the API took, "" when it did
// not: a check's by whether it passed, as the task's result says.
func closeDoneOf(verb string, res any) string {
	switch got := res.(type) {
	case *gen.PeriodCloseSignOffHeaders:
		return "signed"
	case *gen.CloseTaskHeaders:
		switch {
		case verb == ui.TaskComplete:
			return "completed"
		case verb == ui.TaskReopen:
			return "reopened"
		case got.Response.CheckResult.Value.Passed:
			return "passed"
		}
		return "failed"
	}
	return ""
}

// sendClose calls the verb's operation: a completion's or a sign-off's
// note when one was typed, a reopening's reason.
func (s *Server) sendClose(ctx context.Context, id uuid.UUID, ifMatch, key string, t closeTyped) (any, error) {
	note := gen.OptString{}
	if strings.TrimSpace(t.text) != "" {
		note = gen.NewOptString(t.text)
	}
	switch t.verb {
	case ui.TaskComplete:
		var body gen.OptCloseTaskComplete
		if note.Set {
			body = gen.NewOptCloseTaskComplete(gen.CloseTaskComplete{Note: note})
		}
		return s.API.CompleteCloseTask(ctx, body, gen.CompleteCloseTaskParams{ID: id, Code: t.task, IfMatch: ifMatch, IdempotencyKey: key})
	case ui.TaskCheck:
		return s.API.CheckCloseTask(ctx, gen.CheckCloseTaskParams{ID: id, Code: t.task, IfMatch: ifMatch, IdempotencyKey: key})
	case ui.TaskReopen:
		return s.API.ReopenCloseTask(ctx, &gen.ReasonInput{Reason: t.text}, gen.ReopenCloseTaskParams{ID: id, Code: t.task, IfMatch: ifMatch, IdempotencyKey: key})
	default: // ui.CloseSignOff: the routes are the verbs of closeOps
		var body gen.OptPeriodCloseSignOffInput
		if note.Set {
			body = gen.NewOptPeriodCloseSignOffInput(gen.PeriodCloseSignOffInput{Note: note})
		}
		return s.API.SignOffPeriodClose(ctx, body, gen.SignOffPeriodCloseParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	}
}

// closeVariances is a close's variance report against the basis the
// query names (listPeriodCloseVariances), the previous period by
// default: the API's rows, figures and totals as they are, with the
// comment form of the row the query chooses (?explain=).
func (s *Server) closeVariances(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	s.showVariances(w, r, p, m, id, http.StatusOK, varCommentTyped{basis: q.Get(ui.FieldBasis), rows: q.Get(ui.FieldRows), account: q.Get(ui.FieldExplain),
		done: q.Get("done"), page: q.Get("page")}, nil)
}

// showVariances reads the close and its report and renders the report
// with status: the comment form of the row chosen holding what the
// person typed, and the API's refusal of what they asked.
func (s *Server) showVariances(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, t varCommentTyped, refused *ui.Refusal) {
	pc, _, ok := s.readClose(w, r, p, m, id)
	if !ok {
		return
	}
	vp := ui.VariancePage{Header: closeHeader(pc, true), Action: variancesPath(id), Back: closePath(id), Basis: t.basis, Rows: t.rows,
		Done: varCommentDone[t.done], Refusal: refused}
	if vp.Basis == "" {
		vp.Basis = defaultBasis
	}
	if params, valid := varianceParams(id, vp, t.page); !valid {
		vp.Invalid, status = true, http.StatusBadRequest
	} else {
		res, err := s.API.ListPeriodCloseVariances(r.Context(), params)
		page, ok := res.(*gen.PeriodCloseVariancePage)
		if !ok {
			prob, show := s.refusal(w, r, p, "listPeriodCloseVariances", res, err)
			if !show {
				return
			}
			vp.Refusal, status = explainIn(i18n.ClosingProblems, i18n.ClosingVariancesRefusedTitle, prob, m), int(prob.Status)
		} else {
			links := rowLinks{id: id, vp: vp, page: t.page, explain: m.may(permComment) && !closeLocked(pc)}
			vp.Report = varianceReport(*page, links)
			if next := page.NextPageToken.Or(""); next != "" {
				vp.Report.More = ui.ListPath(variancesPath(id), links.query("page", next))
			}
			vp.Comment = commentFormOf(*page, p, links, t)
		}
	}
	s.render(w, r, status, ui.Variances(s.page(i18n.ClosingVariancesTitle, ui.ClosingPath, p, m), vp))
}

// varianceParams are the API's filters of the report, and whether the
// page's are valid: a basis as the contract writes one, and rows the
// page offers.
func varianceParams(id uuid.UUID, vp ui.VariancePage, page string) (gen.ListPeriodCloseVariancesParams, bool) {
	params := gen.ListPeriodCloseVariancesParams{ID: id, Basis: vp.Basis, PageSize: gen.NewOptInt32(closingPageSize)}
	valid := variancePattern.MatchString(vp.Basis)
	switch vp.Rows {
	case "":
	case ui.RowsRequiring:
		params.RequiresComment = gen.NewOptBool(true)
	case ui.RowsUnexplained:
		params.Unexplained = gen.NewOptBool(true)
	default:
		valid = false
	}
	if page != "" {
		params.PageToken = gen.NewOptString(page)
	}
	return params, valid
}

// varianceReport is a page of the report as the API gives it, each row
// linked to its comments and, for a person who may write one, to its
// explanation.
func varianceReport(page gen.PeriodCloseVariancePage, links rowLinks) *ui.VarianceReport {
	t := page.Totals
	out := &ui.VarianceReport{Ledger: page.LedgerCode + " " + page.LedgerName, CompareYear: page.ComparisonFiscalYear,
		ComparePeriod: page.ComparisonFiscalPeriod, Plan: strings.TrimSpace(page.PlanCategoryCode.Or("") + " " + page.PlanCategoryName.Or("")),
		Threshold: moneyOf(page.ThresholdAmount), ThresholdPercent: string(page.ThresholdPercent.Or("")), Actual: moneyOf(t.Actual),
		Comparison: moneyOf(t.Comparison), Variance: moneyOf(t.Variance), Count: t.Rows, Requiring: t.RowsRequiringComment, Explained: t.RowsExplained}
	for _, v := range page.Items {
		row := ui.VarianceRow{Number: v.AccountNumber, Name: v.AccountName, Actual: moneyOf(v.Actual), Comparison: moneyOf(v.Comparison),
			Variance: moneyOf(v.Variance), Percent: string(v.VariancePercent.Or("")), Requires: v.RequiresComment, Explained: v.Explained,
			Proposed: v.ProposedComments}
		row.Comments, row.Explain = links.of(v.AccountID)
		if c, ok := v.Comment.Get(); ok {
			row.Stale, row.Comment, row.CommentBy = c.Stale, c.Text, ui.Name{Text: c.AuthorName, Agent: c.AuthorKind == "agent"}
		}
		out.Rows = append(out.Rows, row)
	}
	return out
}
