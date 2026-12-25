package web

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A credit loss run's page (V020): its totals, the movement of the
// allowance and its rows by bucket and group from its report, a page of
// its customers, its posting at its ETag while it is computed
// (postCreditLossRun, which posts only the change against the company's
// run in force) and its reversal with a reason while it is in force
// (reverseCreditLossRun).

// creditLoss is a run's page.
func (s *Server) creditLoss(w http.ResponseWriter, r *http.Request, p *person) {
	id, ok := parsedID(r)
	if !ok {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showCreditLoss(w, r, p, m, id, http.StatusOK, nil, nil)
}

// creditLossRead is how a run's page answers its read refused.
var creditLossRead = docRead{op: "getCreditLossRun", list: ui.CreditLossesPath, title: i18n.CreditLossOne, heading: i18n.CreditLossDocRefused,
	back: i18n.CreditLossBack}

// showCreditLoss reads the run, its report and a page of its customers
// and renders its page with status: its decisions fresh (its current
// ETag, a new key) unless the reversal typed is kept, and the API's
// refusal of what was asked.
func (s *Server) showCreditLoss(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, typed *ui.CreditLossReverseForm,
	refused *ui.Refusal) {
	res, err := s.API.GetCreditLossRun(r.Context(), gen.GetCreditLossRunParams{ID: id})
	run, tag, ok := readTagged(s, w, r, p, m, creditLossRead, res, err, func(got *gen.GetCreditLossRunOKHeaders) (gen.CreditLossRun, string) {
		return got.Response, got.ETag.Or(etag.Format(got.Response.Version))
	})
	if !ok {
		return
	}
	q := r.URL.Query()
	cp := creditLossPage(run, m, s.names(r.Context(), p, creditLossPeople(run)))
	cp.Done, cp.Refusal = creditLossDone[q.Get("done")], refused
	creditLossDecisions(&cp, run, m, p, tag, typed)
	if !s.creditLossReport(w, r, p, m, id, &cp) || !s.creditLossCustomers(w, r, p, m, id, without(q, "done"), &cp) {
		return
	}
	s.render(w, r, status, ui.CreditLossDocument(s.page(i18n.CreditLossOne, ui.CreditLossesPath, p, m), cp))
}

// creditLossPeople are who computed, posted and reversed the run.
func creditLossPeople(run gen.CreditLossRun) []uuid.UUID {
	ids := []uuid.UUID{run.CreatedBy}
	if posted, ok := run.Posting.Get(); ok {
		ids = append(ids, posted.PostedBy)
	}
	if reversed, ok := run.Reversal.Get(); ok {
		ids = append(ids, reversed.ReversedBy)
	}
	return ids
}

// creditLossPage is a run as its page shows it.
func creditLossPage(run gen.CreditLossRun, m me, names map[uuid.UUID]ui.Name) ui.CreditLossPage {
	cp := ui.CreditLossPage{Company: run.CompanyCode, KeyDate: run.KeyDate, Status: labelOf(creditLossStatuses, run.Status),
		MatrixVersion: run.MatrixVersion, Customers: run.CustomerCount, Items: run.ItemCount, Open: moneyOf(run.OpenAmount),
		Credit: moneyOf(run.CreditApplied), Base: moneyOf(run.BaseAmount), Allowance: moneyOf(run.Allowance), CreatedBy: names[run.CreatedBy],
		CreatedAt: run.CreatedAt, Audit: auditLink(m, run.ID),
		Matrix: ui.CreditLossMatrixFor(url.Values{ui.FieldCompany: {run.LegalEntityID.String()}})}
	if posted, ok := run.Posting.Get(); ok {
		cp.PostedAt, cp.PostedBy = &posted.PostedAt, names[posted.PostedBy]
		cp.Entry = creditLossEntryOf(posted.JournalEntryID, posted.JournalEntryNumber, m)
	}
	if reversed, ok := run.Reversal.Get(); ok {
		cp.ReversedAt, cp.ReversedBy, cp.Reason = &reversed.ReversedAt, names[reversed.ReversedBy], reversed.Reason
		cp.ReversalEntry = creditLossEntryOf(reversed.JournalEntryID, reversed.JournalEntryNumber, m)
	}
	return cp
}

// creditLossEntryOf is a run's entry by number, linked for a person who
// may open it; nil for none (a change of zero posts no entry).
func creditLossEntryOf(id gen.OptUUID, number gen.OptString, m me) *ui.CreditLossEntry {
	n, ok := number.Get()
	if !ok {
		return nil
	}
	e := &ui.CreditLossEntry{Number: n}
	if entry, ok := id.Get(); ok && m.may(permReadEntries) {
		e.Path = entryPath(entry)
	}
	return e
}

// creditLossDecisions are the run's posting while it is computed and its
// reversal while it is in force, for a person who may; why there are
// none for one who may not.
func creditLossDecisions(cp *ui.CreditLossPage, run gen.CreditLossRun, m me, p *person, tag string, typed *ui.CreditLossReverseForm) {
	if run.Status != "computed" && run.Status != "posted" {
		return
	}
	if !m.may(permCreditLossWrite) {
		cp.Why = i18n.CreditLossNotYours
		return
	}
	id := run.ID.String()
	if run.Status == "computed" {
		cp.Post = &ui.RunDecision{Action: ui.CreditLossPath(id) + "/" + ui.CreditLossPost, CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
		return
	}
	cp.Reverse = &ui.CreditLossReverseForm{Action: ui.CreditLossPath(id) + "/" + ui.CreditLossReverse, CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
	if typed != nil {
		cp.Reverse.Reason, cp.Reverse.ReasonError, cp.Reverse.Key = typed.Reason, typed.ReasonError, keptOrNew(typed.Key)
	}
}

// creditLossReport reads the run's report: the movement of the allowance
// and its rows. ok is false when the answer is already written; a
// refusal is shown in their place.
func (s *Server) creditLossReport(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, cp *ui.CreditLossPage) bool {
	res, err := s.API.GetCreditLossRunReport(r.Context(), gen.GetCreditLossRunReportParams{ID: id})
	rep, ok := res.(*gen.CreditLossRunReport)
	if !ok {
		cp.ReportError, ok = s.inPlace(w, r, p, m, i18n.ReceivableProblems, "getCreditLossRunReport", res, err, i18n.CreditLossReportRefused,
			"report-refusal")
		return ok
	}
	if prev, ok := rep.PreviousAllowance.Get(); ok {
		v := moneyOf(prev)
		cp.Previous = &v
	}
	if day, ok := rep.PreviousKeyDate.Get(); ok {
		cp.PreviousKeyDate = &day
	}
	change := moneyOf(rep.Change)
	cp.Change, cp.Posted = &change, rep.Posted
	for _, row := range rep.Rows {
		cp.Report = append(cp.Report, ui.CreditLossReportRow{Bucket: ui.ReceivableBucket{Kind: labelOf(agingBuckets, row.Bucket), From: row.DaysFrom.Or(0),
			To: row.DaysTo.Or(0)}, Group: row.GroupCode.Or(""), Customers: row.CustomerCount, Items: row.ItemCount, Open: moneyOf(row.OpenAmount),
			Credit: moneyOf(row.CreditApplied), Base: moneyOf(row.BaseAmount), Rate: row.RatePercent, Allowance: moneyOf(row.Allowance)})
	}
	return true
}

// creditLossCustomers reads a page of the run's customers. ok is false
// when the answer is already written; a refusal is shown in their place.
func (s *Server) creditLossCustomers(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, q url.Values, cp *ui.CreditLossPage) bool {
	res, err := s.API.ListCreditLossRunCustomers(r.Context(), gen.ListCreditLossRunCustomersParams{ID: id,
		PageSize: gen.NewOptInt32(creditLossPageSize), PageToken: optText(q.Get(ui.FieldPage))})
	page, ok := res.(*gen.CreditLossRunCustomerPage)
	if !ok {
		cp.CustomersError, ok = s.inPlace(w, r, p, m, i18n.ReceivableProblems, "listCreditLossRunCustomers", res, err, i18n.CreditLossCustomersRefused,
			"customers-refusal")
		return ok
	}
	for _, c := range page.Items {
		cp.Rows = append(cp.Rows, ui.CreditLossCustomer{Customer: ui.PartyName{Number: c.CustomerNumber, Name: c.CustomerName}, Group: c.GroupCode.Or(""),
			Items: c.ItemCount, Open: moneyOf(c.OpenAmount), Credit: moneyOf(c.CreditApplied), Base: moneyOf(c.BaseAmount), Allowance: moneyOf(c.Allowance)})
	}
	if next := page.NextPageToken.Or(""); next != "" {
		cp.More = ui.CreditLossFor(id.String(), with(q, ui.FieldPage, next))
	}
	return true
}

// postCreditLoss posts the run at the ETag the page was drawn with: done,
// its page says so; refused, it is drawn again with the refusal.
func (s *Server) postCreditLoss(w http.ResponseWriter, r *http.Request, p *person) {
	id, ifMatch, key, m, ok := s.runAction(w, r, p, ui.CreditLossPath, i18n.CreditLossBack)
	if !ok {
		return
	}
	res, err := s.API.PostCreditLossRun(r.Context(), gen.PostCreditLossRunParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, posted := res.(*gen.PostCreditLossRunOKHeaders); posted {
		http.Redirect(w, r, ui.CreditLossPath(id.String())+"?done=posted", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "postCreditLossRun", res, err); show {
		s.showCreditLoss(w, r, p, m, id, int(prob.Status), nil, explainIn(i18n.ReceivableProblems, i18n.CreditLossPostRefused, prob, m))
	}
}

// reverseCreditLoss reverses the run in force at the ETag its page was
// read at: reversed, its page says so; a reason not typed is said beside
// its field with the key kept; refused, the page says why with the reason
// kept and a fresh key.
func (s *Server) reverseCreditLoss(w http.ResponseWriter, r *http.Request, p *person) {
	id, ifMatch, key, m, ok := s.runAction(w, r, p, ui.CreditLossPath, i18n.CreditLossBack)
	if !ok {
		return
	}
	typed := &ui.CreditLossReverseForm{Reason: strings.TrimSpace(r.PostForm.Get(ui.FieldLossReason)), Key: key}
	if typed.Reason == "" {
		typed.ReasonError = i18n.ActionReasonNeeded
		s.showCreditLoss(w, r, p, m, id, http.StatusUnprocessableEntity, typed, nil)
		return
	}
	res, err := s.API.ReverseCreditLossRun(r.Context(), &gen.CreditLossRunReverse{Reason: typed.Reason},
		gen.ReverseCreditLossRunParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, reversed := res.(*gen.PostCreditLossRunOKHeaders); reversed {
		http.Redirect(w, r, ui.CreditLossPath(id.String())+"?done=reversed", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "reverseCreditLossRun", res, err); show {
		typed.Key = ""
		s.showCreditLoss(w, r, p, m, id, int(prob.Status), typed, explainIn(i18n.ReceivableProblems, i18n.CreditLossReverseRefused, prob, m))
	}
}
