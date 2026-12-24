package web

import (
	"maps"
	"net/http"
	"net/url"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A lease contract's modifications and reassessments (batch 142's
// screens, lane scr142; V093, V105; ADR-0073 §12, ADR-0085): the form that
// modifies or reassesses an active contract (createLeaseModification) at
// the version it was opened at, and the list of the modifications
// (listLeaseModifications), both reached from the contract's page. The
// form checks only what it can read (a kind it offers, dates, a whole
// number of months, an amount, a decimal rate, a reason); whether the
// change is one IFRS 16 allows, from which interval, and what it
// remeasures are the API's.

// permLeaseModify modifies or reassesses a contract.
const permLeaseModify = "leases.contract.modify"

// leaseModFieldNames are the modification form's fields as it posts
// them.
var leaseModFieldNames = []string{ui.FieldLeaseKind, ui.FieldLeaseEffective, ui.FieldLeaseChangesFrom, ui.FieldLeaseTerm, ui.FieldLeaseAmount,
	ui.FieldLeaseRate, ui.FieldLeaseReason}

// leaseModAPIFields are the form's fields by the API's names of them: the
// contract's form's and the modification's own.
var leaseModAPIFields = func() map[string]string {
	out := maps.Clone(leaseAPIFields)
	maps.Copy(out, map[string]string{"kind": ui.FieldLeaseKind, "effective_date": ui.FieldLeaseEffective, "changes_from": ui.FieldLeaseChangesFrom})
	return out
}()

// leaseModKinds are a modification's kinds in words.
var leaseModKinds = map[string]i18n.Key{"modification": i18n.LeaseModKindModification, "reassessment": i18n.LeaseModKindReassessment}

// leaseModRoutes routes the modification's form and list; leaseRoutes
// calls it.
func (s *Server) leaseModRoutes(route func(string, http.HandlerFunc)) {
	lease := ui.LeasesPath + "/{id}/"
	route("GET "+lease+ui.LeaseModify, s.signedIn(s.leaseModifyForm))
	route("POST "+lease+ui.LeaseModify, s.signedIn(s.csrf(s.leaseModify)))
	route("GET "+lease+ui.LeaseModifications, s.signedIn(s.leaseModList))
}

// leaseModScreens are the operations of the modification's routes.
var leaseModScreens = func() map[string][]Operation {
	contract := Operation{ID: "getLeaseContract", HiddenBy: permLeaseRead}
	lease := "/leases/{id}/"
	return map[string][]Operation{
		"GET " + lease + ui.LeaseModify:  {opMe, contract},
		"POST " + lease + ui.LeaseModify: {{ID: "createLeaseModification", HiddenBy: permLeaseModify, HumanOnly: true}, opMe, contract},
		"GET " + lease + ui.LeaseModifications: {opMe, contract,
			{ID: "listLeaseModifications", HiddenBy: permLeaseRead}},
	}
}()

// leaseModBarred answers the form for a person who may not modify
// contracts: no form and nothing read; true when it did.
func (s *Server) leaseModBarred(w http.ResponseWriter, r *http.Request, p *person, m me) bool {
	if m.may(permLeaseModify) {
		return false
	}
	s.renderLeaseMod(w, r, p, m, http.StatusForbidden, ui.LeaseModifyForm{Barred: true})
	return true
}

// renderLeaseMod renders the modification's form with status.
func (s *Server) renderLeaseMod(w http.ResponseWriter, r *http.Request, p *person, m me, status int, f ui.LeaseModifyForm) {
	f.CSRF = p.CSRF
	s.render(w, r, status, ui.LeaseModifyPage(s.page(i18n.LeaseModTitle, ui.LeasesPath, p, m), f))
}

// leaseModFormOf is the form of the contract at the ETag with what was
// typed. A contract that is not active is not modified: its form is the
// contract's page's refusal (409), which says so.
func leaseModFormOf(c gen.LeaseContract, tag, key string, values map[string]string) ui.LeaseModifyForm {
	id := c.ID.String()
	return ui.LeaseModifyForm{Number: c.DocumentNumber, Back: ui.LeasePath(id), Action: ui.LeasePart(id, ui.LeaseModify), ETag: tag, Key: key,
		Currency: c.Currency, Values: values}
}

// leaseModifyForm is the modification's form, empty.
func (s *Server) leaseModifyForm(w http.ResponseWriter, r *http.Request, p *person) {
	id, ok := s.leaseID(w, r)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok || s.leaseModBarred(w, r, p, m) {
		return
	}
	c, tag, ok := s.leaseRead(w, r, p, m, id)
	if !ok {
		return
	}
	s.renderLeaseMod(w, r, p, m, http.StatusOK, leaseModFormOf(c, tag, uuid.NewString(), map[string]string{ui.FieldLeaseKind: "modification"}))
}

// leaseModify modifies the contract at the version the form was opened
// at: done, the modifications' list says so; refused, the form says why
// with what was typed kept, at the contract's version now.
func (s *Server) leaseModify(w http.ResponseWriter, r *http.Request, p *person) {
	id, ok := s.leaseID(w, r)
	if !ok {
		return
	}
	ifMatch, key, ok := s.formFields(w, r, ui.LeasePath(id.String()), i18n.LeaseBackTo)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok || s.leaseModBarred(w, r, p, m) {
		return
	}
	c, tag, ok := s.leaseRead(w, r, p, m, id)
	if !ok {
		return
	}
	t := leaseTypedOf(r, leaseModFieldNames)
	f := leaseModFormOf(c, ifMatch, key, t.values)
	body := leaseModBody(&t, c.Currency)
	if body == nil {
		f.Errors = t.errs
		s.renderLeaseMod(w, r, p, m, http.StatusUnprocessableEntity, f)
		return
	}
	res, err := s.API.CreateLeaseModification(r.Context(), body, gen.CreateLeaseModificationParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.LeaseModificationHeaders); ok {
		http.Redirect(w, r, ui.LeasePart(id.String(), ui.LeaseModifications)+"?done=modified", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createLeaseModification", res, err); show {
		f.Errors, f.Refusal = leaseModErrors(prob), explainIn(i18n.LeaseProblems, i18n.LeaseModRefused, prob, m)
		f.ETag, f.Key = tag, keptOrNew("")
		s.renderLeaseMod(w, r, p, m, int(prob.Status), f)
	}
}

// leaseModErrors are the fields a refusal names, each said with the
// refusal's code in the lane's words (or the code itself).
func leaseModErrors(prob gen.Problem) map[string]ui.FormSaid {
	errs := map[string]ui.FormSaid{}
	for _, fe := range prob.Errors {
		if name, ok := leaseModAPIFields[fe.Field]; ok {
			errs[name] = ui.FormSaid{Key: i18n.LeaseProblems[prob.Code], Code: prob.Code}
		}
	}
	return errs
}

// leaseModBody checks what was typed: a kind the form offers, the
// effective date, an optional first day the changes apply from, an
// optional term of whole months from 1 to 600, an optional payment in the
// contract's currency, an optional rate and the reason; the body, or nil
// with what is wrong said.
func leaseModBody(t *leaseTyped, currency string) *gen.LeaseModificationCreate {
	v := t.values
	body := gen.LeaseModificationCreate{Kind: v[ui.FieldLeaseKind], Reason: v[ui.FieldLeaseReason]}
	if _, known := leaseModKinds[body.Kind]; !known {
		t.wrong(ui.FieldLeaseKind, i18n.LeaseModKindNeeded)
	}
	if day, k := dateParam(v[ui.FieldLeaseEffective]); k != "" || !day.Set {
		t.wrong(ui.FieldLeaseEffective, i18n.LeaseModEffectiveNeeded)
	} else {
		body.EffectiveDate = day.Value
	}
	if day, k := dateParam(v[ui.FieldLeaseChangesFrom]); k != "" {
		t.wrong(ui.FieldLeaseChangesFrom, i18n.ActionDateInvalid)
	} else {
		body.ChangesFrom = day
	}
	if n, k := numberIn(v[ui.FieldLeaseTerm], 1, 600, i18n.LeaseTermInvalid); k != "" {
		t.wrong(ui.FieldLeaseTerm, k)
	} else if n > 0 {
		body.TermMonths = gen.NewOptInt32(n)
	}
	if v[ui.FieldLeaseAmount] != "" {
		if a, k := amountTyped(t.loc, v[ui.FieldLeaseAmount]); k != "" {
			t.wrong(ui.FieldLeaseAmount, k)
		} else {
			body.PaymentAmount = gen.NewOptMoney(gen.Money{Amount: a, Currency: currency})
		}
	}
	if v[ui.FieldLeaseRate] != "" {
		body.AnnualDiscountRatePercent = optional(t.rate())
	}
	if k := collectionReason(body.Reason, maxLeaseModReason); k != "" {
		t.wrong(ui.FieldLeaseReason, k)
	}
	if len(t.errs) > 0 {
		return nil
	}
	return &body
}

// maxLeaseModReason is the longest reason the API keeps for a
// modification.
const maxLeaseModReason = 500

// leaseModList is the contract's modifications, the latest schedule
// version first as the API orders them, with the way to its form.
func (s *Server) leaseModList(w http.ResponseWriter, r *http.Request, p *person) {
	id, ok := s.leaseID(w, r)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	c, _, ok := s.leaseRead(w, r, p, m, id)
	if !ok {
		return
	}
	q := r.URL.Query()
	l := ui.LeaseModificationList{Number: c.DocumentNumber, Back: ui.LeasePath(id.String()), Done: leaseDone[q.Get("done")]}
	if c.Status == "active" && m.may(permLeaseModify) {
		l.Modify = ui.LeasePart(id.String(), ui.LeaseModify)
	}
	params := gen.ListLeaseModificationsParams{ID: id, PageSize: gen.NewOptInt32(leasePageSize)}
	setString(&params.PageToken, q.Get(ui.FieldPage))
	res, err := s.API.ListLeaseModifications(r.Context(), params)
	status := http.StatusOK
	page, ok := res.(*gen.LeaseModificationPage)
	if !ok {
		prob, show := s.refusal(w, r, p, "listLeaseModifications", res, err)
		if !show {
			return
		}
		l.Refusal, status = explainIn(i18n.LeaseProblems, i18n.LeaseModsRefused, prob, m), int(prob.Status)
	} else {
		for _, md := range page.Items {
			l.Rows = append(l.Rows, leaseModRow(md, m))
		}
		l.More = nextList(func(v url.Values) string { return ui.LeaseModificationsFor(id.String(), v) }, q, page.NextPageToken)
	}
	s.render(w, r, status, ui.LeaseModificationsPage(s.page(i18n.LeaseModsTitle, ui.LeasesPath, p, m), l))
}

// leaseModRow is a modification as the list shows it.
func leaseModRow(md gen.LeaseModification, m me) ui.LeaseModificationRow {
	row := ui.LeaseModificationRow{Version: md.ScheduleVersion, Kind: labelOf(leaseModKinds, md.Kind), Effective: md.EffectiveDate,
		ChangesFrom: md.ChangesFrom, TermBefore: md.TermMonthsBefore, TermAfter: md.TermMonthsAfter, PaymentBefore: moneyOf(md.PaymentBefore),
		PaymentAfter: moneyOf(md.PaymentAfter), RateBefore: md.AnnualDiscountRatePercentBefore, RateAfter: md.AnnualDiscountRatePercentAfter,
		LiabilityBefore: moneyOf(md.LiabilityBefore), LiabilityAfter: moneyOf(md.LiabilityAfter), RightOfUseBefore: moneyOf(md.RightOfUseBefore),
		RightOfUseAfter: moneyOf(md.RightOfUseAfter), ProfitOrLoss: moneyOf(md.ProfitOrLoss), Reason: md.Reason}
	if e, ok := md.JournalEntryID.Get(); ok {
		entry := leaseEntryOf(m, e, md.JournalEntryYear.Or(0), md.JournalEntryNumber.Or(""))
		row.Entry = &entry
	}
	return row
}

// leaseRunPayments are the run's posted payments as its page shows them:
// the page of them the address asks for, by its own first payment
// (ui.FieldLeasePaymentsFrom), so the postings' page stays as it is.
func leaseRunPayments(run gen.LeaseRun, q url.Values, m me) ui.LeaseRunPayments {
	out := ui.LeaseRunPayments{Count: run.PaymentCount, Amount: moneyOf(run.PaymentAmount)}
	id, kept := run.ID.String(), without(q, "done")
	page := func(v url.Values) string {
		return ui.LeaseRunFor(id, with(kept, ui.FieldLeasePaymentsFrom, v.Get(ui.FieldLeaseFrom)))
	}
	var start, end int
	start, end, out.Prev, out.More = leaseWindow(len(run.Payments), url.Values{ui.FieldLeaseFrom: {q.Get(ui.FieldLeasePaymentsFrom)}}, page)
	for _, pm := range run.Payments[start:end] {
		out.Rows = append(out.Rows, ui.LeaseRunPayment{Number: pm.DocumentNumber, Path: ui.LeasePath(pm.LeaseContractID.String()),
			Lessor: ui.PartyName{Number: pm.LessorNumber, Name: pm.LessorName}, First: pm.FirstPaymentNo, Last: pm.LastPaymentNo,
			Amount: moneyOf(pm.PaymentAmount), Posted: pm.PostingDate, Entry: leaseEntryOf(m, pm.JournalEntryID, pm.JournalEntryYear, pm.JournalEntryNumber)})
	}
	return out
}
