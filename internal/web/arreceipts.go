package web

import (
	"maps"
	"net/http"
	"net/url"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Incoming payments: the list, the unapplied receipts, a payment with its
// applications, the form that applies one to open items, and its reset (batch
// 119, lane receipts; ADR-0052 §2, ADR-0063 §6, ADR-0085). This file is the
// lane's: its routes, its inventory, the two lists and a payment's page with
// its reset. The forms that apply a receipt, or what a payment left on
// account, are in arreceipts_form.go. routes.go and operations.go already
// call both and need no further change.

// arReceiptRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) arReceiptRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.ArReceiptsPath, s.signedIn(s.arReceiptList))
	route("GET "+ui.UnappliedArReceiptsPath, s.signedIn(s.arUnappliedList))
	route("GET "+ui.NewArReceiptPath, s.signedIn(s.newArReceipt))
	route("POST "+ui.NewArReceiptPath, s.signedIn(s.csrf(s.createArReceipt)))
	route("GET "+ui.ArReceiptsPath+"/{id}", s.signedIn(s.arReceiptDoc))
	route("POST "+ui.ArReceiptsPath+"/{id}/"+ui.ArReceiptReset, s.signedIn(s.csrf(s.arReceiptReset)))
	route("GET "+ui.ArReceiptsPath+"/{id}/"+ui.ArReceiptApply, s.signedIn(s.arReceiptApplyForm))
	route("POST "+ui.ArReceiptsPath+"/{id}/applications/{no}/"+ui.ArReceiptApplicationReset, s.signedIn(s.csrf(s.arReceiptUndo)))
	route("POST "+ui.ArReceiptsPath+"/{id}/"+ui.ArReceiptApply, s.signedIn(s.csrf(s.arReceiptApply)))
}

// The receivables' read (incoming payments, the receipts not yet
// applied) is permReadReceivables (receivables.go); permApplyArReceipts
// applies a receipt or a
// credit on account and resets a payment (createIncomingPayment,
// applyIncomingPaymentOnAccount, resetIncomingPayment).
const (
	permApplyArReceipts = "receivables.payment.apply"
)

// The lane's reads, a page's at most six (ADR-0052 §10): the lists name
// their companies; the form finds its receipt among the company's
// unapplied receipts of its day, looks the customer up by number and
// lists its open items; a payment's page is its one read, its forms the
// payment's and its customer's open items.
var (
	opArReceipt      = Operation{ID: "getIncomingPayment", HiddenBy: permReadReceivables}
	opArReceipts     = []Operation{opMe, opCompanies, {ID: "listIncomingPayments", HiddenBy: permReadReceivables}}
	opArUnapplied    = Operation{ID: "listUnappliedReceipts", HiddenBy: permReadReceivables}
	opArReceiptForm  = []Operation{opMe, opArUnapplied, opSupplier, opListItems, opRcptProposals, opPickList}
	opArReceiptPage  = []Operation{opMe, opArReceipt}
	opArReceiptApply = []Operation{opMe, opArReceipt, opListItems}
)

// arReceiptScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract. Every write
// is x-agent: false.
var arReceiptScreens = map[string][]Operation{
	"GET /receipts":           opArReceipts,
	"GET /receipts/unapplied": {opMe, opCompanies, opArUnapplied, opRcptProposals},
	"GET /receipts/new":       opArReceiptForm,
	"POST /receipts/new": append([]Operation{{ID: "createIncomingPayment", HiddenBy: permApplyArReceipts, HumanOnly: true}},
		opArReceiptForm...),
	"GET /receipts/{id}": opArReceiptPage,
	"POST /receipts/{id}/reset": append([]Operation{{ID: "resetIncomingPayment", HiddenBy: permApplyArReceipts, HumanOnly: true}},
		opArReceiptPage...),
	"POST /receipts/{id}/applications/{no}/reset": append([]Operation{{ID: "resetIncomingPaymentApplication", HiddenBy: permApplyArReceipts,
		HumanOnly: true}}, opArReceiptPage...),
	"GET /receipts/{id}/apply": opArReceiptApply,
	"POST /receipts/{id}/apply": append([]Operation{{ID: "applyIncomingPaymentOnAccount", HiddenBy: permApplyArReceipts, HumanOnly: true}},
		opArReceiptApply...),
}

// arReceiptPageSize is how many payments, and how many receipts, a list
// page shows.
const arReceiptPageSize = 25

// arReceiptProblems are the lane's own messages before the clearings':
// a payment clears open items as a clearing does, and is refused for the
// same reasons about them.
var arReceiptProblems = func() map[string]i18n.Key {
	out := maps.Clone(clearingProblems)
	maps.Copy(out, i18n.ArReceiptProblems)
	return out
}()

// arReceiptStatuses are a payment's statuses in words.
var arReceiptStatuses = map[string]i18n.Key{"applied": i18n.ArReceiptStatusApplied, "reset": i18n.ArReceiptStatusReset}

// arReceiptDone is the notice of what was just done to a payment.
var arReceiptDone = map[string]i18n.Key{"applied": i18n.ArReceiptDoneApplied, "reset": i18n.ArReceiptDoneReset, "undone": i18n.ArDocDoneUndone}

// arReceiptPath is an incoming payment's page.
func arReceiptPath(id uuid.UUID) string { return ui.ArReceiptPath(id.String()) }

// arReceiptList is the incoming payments' list: a company's, or every
// company's the person may see, the latest first.
func (s *Server) arReceiptList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	l := ui.ArReceiptList{Companies: companyOptions(s.companies(ctx, m), q.Get(ui.FieldCompany)),
		Unapplied: ui.UnappliedArReceiptsFor(url.Values{ui.FieldCompany: {q.Get(ui.FieldCompany)}}), Refunds: refundsLink(q)}
	params := gen.ListIncomingPaymentsParams{PageSize: gen.NewOptInt32(arReceiptPageSize), OrderBy: gen.NewOptString("posting_date desc")}
	status, valid := http.StatusOK, false
	if params.LegalEntityID, params.PageToken, valid = companyAndPage(q); !valid {
		l.Invalid, status = true, http.StatusBadRequest
	} else {
		res, err := s.API.ListIncomingPayments(ctx, params)
		page, ok := readList[gen.IncomingPaymentPage](s, w, r, p, m, "listIncomingPayments", res, err, i18n.ArReceiptRefusedTitle, &l.Refusal, &status)
		if !ok {
			return
		}
		if page != nil {
			for _, ip := range page.Items {
				l.Rows = append(l.Rows, ui.ArReceiptRow{Path: arReceiptPath(ip.ID), Number: ip.DocumentNumber, Date: ip.PostingDate,
					Company: ip.CompanyCode + " " + ip.CompanyName, Customer: ui.PartyName{Number: ip.CustomerNumber, Name: ip.CustomerName}, Amount: moneyOf(ip.Amount),
					Reset: ip.Status == "reset"})
			}
			l.More = nextList(ui.ArReceiptsFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.ArReceipts(s.page(i18n.ArReceiptTitle, ui.ArReceiptsPath, p, m), l))
}

// arUnappliedList is a company's receipts not yet applied (the default
// company, defaultCompany, until another is chosen), the latest first, each with the way
// to apply it for a person who may.
func (s *Server) arUnappliedList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	l := ui.ArUnappliedList{Companies: companyOptions(s.companies(ctx, m), q.Get(ui.FieldCompany))}
	status := http.StatusOK
	company, err := uuid.Parse(defaultCompanyIn(q, recentCompany(r), l.Companies))
	if err != nil {
		l.Invalid, status = true, http.StatusBadRequest
	} else {
		params := gen.ListUnappliedReceiptsParams{LegalEntityID: company, PageSize: gen.NewOptInt32(arReceiptPageSize), OrderBy: gen.NewOptString("posting_date desc")}
		if v := q.Get(ui.FieldPage); v != "" {
			params.PageToken = gen.NewOptString(v)
		}
		// Each receipt's open proposal, to link it: read first, so that the
		// receipts' own read is the one the page's answer follows.
		links := s.openProposals(ctx, m, company, gen.OptUUID{})
		res, err := s.API.ListUnappliedReceipts(ctx, params)
		page, ok := readList[gen.UnappliedReceiptPage](s, w, r, p, m, "listUnappliedReceipts", res, err, i18n.ArReceiptUnappliedRefused, &l.Refusal, &status)
		if !ok {
			return
		}
		if page != nil {
			for _, u := range page.Items {
				row := unappliedRow(u, m, m.may(permApplyArReceipts))
				row.Proposal = links[u.JournalEntryID]
				l.Rows = append(l.Rows, row)
			}
			l.Proposals, l.Run = s.unappliedProposals(p, m, company)
			l.More = nextList(ui.UnappliedArReceiptsFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.ArUnapplied(s.page(i18n.ArReceiptUnappliedLink, ui.ArReceiptsPath, p, m), l))
}

// unappliedRow is a receipt as the lists and the form show it: its entry
// and the statement line linked for a person who may read them, and,
// when apply, the form applying it, which finds it again by its company
// and day.
func unappliedRow(u gen.UnappliedReceipt, m me, apply bool) ui.ArUnappliedRow {
	row := ui.ArUnappliedRow{Entry: entryIf(m, u.JournalEntryID), Number: u.JournalEntryNumber, Date: u.PostingDate, Text: u.Text.Or(""),
		Account: u.AccountNumber + " " + u.AccountName, Bank: u.HouseBankCode, Amount: moneyOf(u.Amount), StatementRef: u.BankStatementRef.Or(""),
		Line: u.BankStatementLineNo.Or(0)}
	if id, ok := u.BankStatementID.Get(); ok && m.may(permReadStatements) {
		row.Statement = statementPath(id)
	}
	if apply {
		row.Apply = ui.NewArReceiptFor(url.Values{ui.FieldCompany: {u.LegalEntityID.String()}, ui.FieldArReceipt: {u.JournalEntryID.String()},
			ui.FieldArReceiptDay: {u.PostingDate.Format("2006-01-02")}})
	}
	return row
}

// arReceiptDoc is an incoming payment's page.
func (s *Server) arReceiptDoc(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showArReceipt(w, r, p, m, id, http.StatusOK, arReceiptTyped{}, nil)
}

// showArReceipt reads the payment and renders its page with status: its
// forms fresh (the payment's current ETag, new idempotency keys) holding
// what the person typed, and the API's refusal of what they asked.
func (s *Server) showArReceipt(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, typed arReceiptTyped,
	refused *ui.Refusal) {
	res, err := s.API.GetIncomingPayment(r.Context(), gen.GetIncomingPaymentParams{ID: id})
	got, ok := res.(*gen.GetIncomingPaymentOKHeaders)
	if !ok {
		s.docRefused(w, r, p, m, "getIncomingPayment", res, err, ui.ArReceiptsPath, i18n.ArReceiptDocTitle, i18n.ArReceiptDocRefused, i18n.ArReceiptBack)
		return
	}
	ip := got.Response
	rp := arReceiptPage(ip, m)
	rp.Done, rp.Refusal = arReceiptDone[r.URL.Query().Get("done")], refused
	tag := got.ETag.Or(etag.Format(ip.Version))
	arReceiptOffers(&rp, ip, p, m, tag, typed)
	if ip.Status == "applied" && m.may(permApplyArReceipts) {
		reset := typed.reset
		reset.Action, reset.CSRF, reset.ETag, reset.Key = arReceiptPath(id)+"/"+ui.ArReceiptReset, p.CSRF, tag, uuid.NewString()
		rp.Reset = &reset
		if rp.OnAccountOpen != nil {
			rp.Apply = arReceiptPath(id) + "/" + ui.ArReceiptApply
		}
		rp.Undo = undoForm(ip, p, tag, typed.undo)
	}
	s.render(w, r, status, ui.ArReceipt(s.page(i18n.ArReceiptDocTitle, ui.ArReceiptsPath, p, m), rp))
}

// arReceiptPage is the payment as its page shows it, its entries and
// statement linked for a person who may read them. What it left on
// account is still open while its open amount is not zero, as the API
// writes it.
func arReceiptPage(ip gen.IncomingPayment, m me) ui.ArReceiptPage {
	rp := ui.ArReceiptPage{Number: ip.DocumentNumber, Status: labelOf(arReceiptStatuses, ip.Status), Company: ip.CompanyCode + " " + ip.CompanyName,
		Customer: ip.CustomerNumber + " " + ip.CustomerName, Date: ip.PostingDate, Amount: moneyOf(ip.Amount), Difference: moneyOf(ip.Difference),
		CashDiscount: moneyOf(ip.CashDiscount), Receipt: entryIf(m, ip.ReceiptJournalEntryID), ReceiptNumber: ip.ReceiptJournalEntryNumber,
		ReceiptAccount: ip.ReceiptAccountNumber + " " + ip.ReceiptAccountName, StatementRef: ip.ReceiptBankStatementRef.Or(""),
		StatementLine: ip.ReceiptBankStatementLineNo.Or(0), Clearing: entryIf(m, ip.JournalEntryID), ClearingNumber: ip.JournalEntryNumber}
	if sid, ok := ip.ReceiptBankStatementID.Get(); ok && m.may(permReadStatements) {
		rp.Statement = statementPath(sid)
	}
	if oa, ok := ip.OnAccount.Get(); ok {
		amount := moneyOf(oa.Amount)
		rp.OnAccount = &amount
		if open := moneyOf(oa.OpenAmount); !ui.Zero(open.Amount) {
			rp.OnAccountOpen = &open
		}
	}
	if rs, ok := ip.Reset.Get(); ok {
		rp.ResetAt, rp.ResetReason, rp.ResetEntry = &rs.CreatedAt, rs.Reason, entryIf(m, rs.JournalEntryID)
	}
	rp.Applications = receiptApplications(ip, m)
	for _, it := range ip.Items {
		rp.Items = append(rp.Items, ui.ArReceiptItem{Number: it.JournalEntryNumber, Entry: entryIf(m, it.JournalEntryID),
			Customer: ui.PartyName{Number: it.CustomerNumber, Name: it.CustomerName}, Reference: it.Reference, Amount: moneyOf(it.Amount), ItemAmount: moneyOf(it.ItemAmount),
			Application: it.ApplicationNo})
	}
	return rp
}

// arReceiptReset undoes the payment at the version the page was read
// at: done, its page says so; refused (an application of its credit in
// force, a period closed, a version passed), the page says why and keeps
// the reason typed.
func (s *Server) arReceiptReset(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, arReceiptPath(id), i18n.ArReceiptBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	reset := ui.ArReceiptResetForm{Reason: r.PostForm.Get(ui.FieldComment)}
	if reset.ReasonError = reasonError(reset.Reason, true); reset.ReasonError == "" {
		reset.ReasonError = textError(reset.Reason, maxResetReason)
	}
	if reset.ReasonError != "" {
		s.showArReceipt(w, r, p, m, id, http.StatusUnprocessableEntity, arReceiptTyped{reset: reset}, nil)
		return
	}
	res, err := s.API.ResetIncomingPayment(r.Context(), &gen.IncomingPaymentReset{Reason: reset.Reason},
		gen.ResetIncomingPaymentParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.ResetIncomingPaymentApplicationOKHeaders); ok {
		http.Redirect(w, r, arReceiptPath(id)+"?done=reset", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "resetIncomingPayment", res, err); show {
		s.showArReceipt(w, r, p, m, id, int(prob.Status), arReceiptTyped{reset: reset}, explainIn(arReceiptProblems, i18n.ArReceiptResetRefused, prob, m))
	}
}

// maxResetReason is the longest reason the API keeps for a reset.
const maxResetReason = 200

// entryIf is a journal entry's page for a person who may read entries,
// else "" (its number is shown alone).
func entryIf(m me, id uuid.UUID) string {
	if !m.may(permReadEntries) {
		return ""
	}
	return entryPath(id)
}
