package web

import (
	"net/http"
	"net/url"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A lease contract's page (getLeaseContract with getLeaseSchedule;
// ADR-0073 §3-§8): its terms, its payments or its schedule by the tab
// the address names, a page of 25 lines at a time, and, once active,
// what its activation posted with the journal entry. A draft offers its
// activation (activateLeaseContract), which posts the right-of-use asset
// against the lease liability on the commencement date: the danger kind,
// the amounts it posts shown as the schedule gives them, at the version
// the page read with the form's own idempotency key. Done, the page says
// so; refused, it is drawn again fresh from the API with the refusal.

// leaseDoc is a contract's page.
func (s *Server) leaseDoc(w http.ResponseWriter, r *http.Request, p *person) {
	id, ok := s.leaseID(w, r)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showLease(w, r, p, m, id, http.StatusOK, nil)
}

// showLease reads the contract and its schedule and renders its page
// with status: its activation fresh (the contract's current ETag, a new
// idempotency key), and the API's refusal of what was asked.
func (s *Server) showLease(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, refused *ui.Refusal) {
	c, tag, ok := s.leaseRead(w, r, p, m, id)
	if !ok {
		return
	}
	q := r.URL.Query()
	lp := leasePageOf(c, m)
	lp.Done, lp.Refusal, lp.Tab = leaseDone[q.Get("done")], refused, q.Get(ui.FieldLeaseTab)
	if lp.Tab != ui.LeaseTabSchedule {
		lp.Tab = ""
	}
	for _, t := range []struct {
		tab   string
		label i18n.Key
	}{{"", i18n.LeasePaymentsTitle}, {ui.LeaseTabSchedule, i18n.LeaseScheduleTitle}} {
		lp.Tabs = append(lp.Tabs, ui.StatusTab{Label: t.label, Path: ui.LeaseFor(lp.ID, url.Values{ui.FieldLeaseTab: {t.tab}}), Current: t.tab == lp.Tab})
	}
	page := func(v url.Values) string { return ui.LeaseFor(lp.ID, v) }
	start, end, prev, next := leaseWindow(len(c.Payments), q, page)
	for _, pm := range c.Payments[start:end] {
		lp.Payments = append(lp.Payments, ui.LeasePayment{No: pm.PaymentNo, Due: pm.DueDate, Amount: moneyOf(pm.Amount)})
	}
	lp.PaymentsPrev, lp.PaymentsMore = prev, next
	res, err := s.API.GetLeaseSchedule(r.Context(), gen.GetLeaseScheduleParams{ID: id})
	if sc, isSchedule := res.(*gen.LeaseSchedule); isSchedule {
		lp.Schedule = leaseScheduleOf(*sc, q, page)
	} else if lp.ScheduleError, ok = s.inPlace(w, r, p, m, i18n.LeaseProblems, "getLeaseSchedule", res, err, i18n.LeaseScheduleRefused,
		"schedule-refusal"); !ok {
		return
	}
	if c.Status == "draft" && m.may(permLeaseActivate) {
		lp.Activate = &ui.LeaseAction{Action: ui.LeasePart(lp.ID, ui.LeaseActivate), CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
	}
	s.render(w, r, status, ui.Lease(s.page(i18n.LeaseDocTitle, ui.LeasesPath, p, m), lp))
}

// leasePageOf is the contract as its page shows it, with the links the
// person may follow: its correction, the runs and the split.
func leasePageOf(c gen.LeaseContract, m me) ui.LeasePage {
	id := c.ID.String()
	lp := ui.LeasePage{ID: id, Number: c.DocumentNumber, Path: ui.LeasePath(id), Company: c.CompanyCode,
		Lessor: ui.PartyName{Number: c.LessorNumber, Name: c.LessorName}, Center: c.CostCenterCode, CenterPath: centerLink(m, c.CostCenterID),
		Start: c.CommencementDate, End: c.EndDate, Term: c.TermMonths, Count: c.PaymentCount, Payment: moneyOf(c.PaymentAmount),
		Total: moneyOf(c.TotalPayments), Frequency: labelOf(leaseFrequencies, c.PaymentFrequency), Timing: labelOf(leaseTimings, c.PaymentTiming),
		Rate: c.AnnualDiscountRatePercent, Status: labelOf(leaseStatuses, c.Status), State: c.Status,
		Liability: optionalMoneyOf(c.LeaseLiability), RightOfUse: optionalMoneyOf(c.RightOfUseAsset),
		Runs: ui.LeaseRunsFor(url.Values{ui.FieldCompany: {c.LegalEntityID.String()}})}
	if e, ok := c.JournalEntryID.Get(); ok {
		entry := leaseEntryOf(m, e, c.JournalEntryYear.Or(0), c.JournalEntryNumber.Or(""))
		lp.Entry = &entry
	}
	if m.may(permLeaseWrite) {
		lp.Edit = ui.LeasePart(id, ui.LeaseEdit)
	}
	if c.Status == "active" {
		lp.Split = ui.LeaseSplitFor(url.Values{ui.FieldCompany: {c.LegalEntityID.String()}})
		lp.Modifications = ui.LeasePart(id, ui.LeaseModifications)
		if m.may(permLeaseModify) {
			lp.Modify = ui.LeasePart(id, ui.LeaseModify)
		}
	}
	return lp
}

// leaseScheduleOf is the schedule as the page shows it: its figures and
// the page of its lines the address asks for.
func leaseScheduleOf(sc gen.LeaseSchedule, q url.Values, page func(url.Values) string) *ui.LeaseSchedule {
	out := &ui.LeaseSchedule{Liability: moneyOf(sc.LeaseLiability), StartPayment: moneyOf(sc.CommencementPayment), RightOfUse: moneyOf(sc.RightOfUseAsset),
		PerYear: sc.PaymentsPerYear, Payments: moneyOf(sc.Totals.Payments), Interest: moneyOf(sc.Totals.Interest),
		Depreciation: moneyOf(sc.Totals.Depreciation)}
	var start, end int
	start, end, out.Prev, out.More = leaseWindow(len(sc.Lines), with(q, ui.FieldLeaseTab, ui.LeaseTabSchedule), page)
	for _, l := range sc.Lines[start:end] {
		out.Lines = append(out.Lines, ui.LeaseLine{No: l.LineNo, Start: l.PeriodStart, End: l.PeriodEnd, Paid: l.PaymentDate,
			Opening: moneyOf(l.OpeningLiability), Payment: moneyOf(l.Payment), Interest: moneyOf(l.Interest), Closing: moneyOf(l.ClosingLiability),
			Depreciation: moneyOf(l.Depreciation), RightOfUse: moneyOf(l.RightOfUseClosing)})
	}
	return out
}

// leaseActivate activates the draft at the version the page read: done,
// the page says so with what was posted; refused, it is drawn again with
// the refusal.
func (s *Server) leaseActivate(w http.ResponseWriter, r *http.Request, p *person) {
	id, ok := s.leaseID(w, r)
	if !ok {
		return
	}
	ifMatch, key, ok := s.formFields(w, r, ui.LeasePath(id.String()), i18n.LeaseBackTo)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.ActivateLeaseContract(r.Context(), gen.ActivateLeaseContractParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.UpdateLeaseContractOKHeaders); ok {
		http.Redirect(w, r, ui.LeasePath(id.String())+"?done=activated", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "activateLeaseContract", res, err); show {
		s.showLease(w, r, p, m, id, int(prob.Status), explainIn(i18n.LeaseProblems, i18n.LeaseActivateRefused, prob, m))
	}
}
