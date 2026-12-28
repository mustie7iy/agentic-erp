package web

import (
	"net/http"
	"net/url"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A dunning run's letters and e-mails (lane scrdun; V071, ADR-0052 §2,
// ADR-0065 As built V071, ADR-0085): a notice written out as its letter
// (getDunningLetter), the send of a confirmed run's notices
// (sendDunningRun, on the run's page) and the run's notices as e-mails
// (listDunningEmails); the addresses they go to are in
// dunning_recipients.go. Reading is by the dunning runs' read permission,
// sending and the addresses' writes by the run permission, each the
// operation's own (advisory, ADR-0052 §7: the API decides each call). The
// letter's text, an e-mail's status and what a send queued are the API's;
// the workspace counts and writes nothing of them.

// dunningEmailStatuses are the e-mail statuses the catalog names, and
// dunningEmailTabs the list's tabs (every status first).
var (
	dunningEmailStatuses = map[string]i18n.Key{"pending": i18n.DunMailStatusPending, "sent": i18n.DunMailStatusSent,
		"failed": i18n.DunMailStatusFailed, "withdrawn": i18n.DunMailStatusWithdrawn, "no_address": i18n.DunMailStatusNoAddress}
	dunningEmailTabs = []string{"", "pending", "sent", "failed", "withdrawn", "no_address"}
	// dunningLetterSources are where a letter's text came from.
	dunningLetterSources = map[string]i18n.Key{"configured": i18n.DunMailSourceConfigured, "shipped": i18n.DunMailSourceShipped}
)

// dunningMailRoutes routes the letters', e-mails' and addresses' pages;
// routes.go's screenRoutes calls it.
func (s *Server) dunningMailRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.DunningPath+"/{id}/notices/{notice}/letter", s.signedIn(s.dunningLetter))
	route("POST "+ui.DunningPath+"/{id}/"+ui.DunningSend, s.signedIn(s.csrf(s.sendDunningRun)))
	route("GET "+ui.DunningPath+"/{id}/emails", s.signedIn(s.dunningEmails))
	route("GET "+ui.DunningRecipientsPath, s.signedIn(s.dunningRecipients))
	route("GET "+ui.DunningRecipientNewPath, s.signedIn(s.newDunningRecipient))
	route("POST "+ui.DunningRecipientNewPath, s.signedIn(s.csrf(s.createDunningRecipient)))
	route("GET "+ui.DunningRecipientsPath+"/{id}/change", s.signedIn(s.dunningRecipientChange))
	route("POST "+ui.DunningRecipientsPath+"/{id}/change", s.signedIn(s.csrf(s.updateDunningRecipient)))
}

// The reads of the addresses' pages.
var (
	opDunningRecipients   = []Operation{opMe, opCompanies, {ID: "listDunningRecipients", HiddenBy: permReadDunning}}
	opDunningRecipientNew = []Operation{opMe, opCompanies}
)

// dunningMailScreens are the operations each of the routes calls, by its
// pattern; operations.go's Screens takes them in. Every write is a
// person's alone (x-agent: false).
var dunningMailScreens = map[string][]Operation{
	"GET /dunning/{id}/notices/{notice}/letter": {opMe, {ID: "getDunningLetter", HiddenBy: permReadDunning}},
	"POST /dunning/{id}/send": append([]Operation{{ID: "sendDunningRun", HiddenBy: permRunDunning, HumanOnly: true}},
		opDunningRun...),
	"GET /dunning/{id}/emails":    {opMe, {ID: "getDunningRun", HiddenBy: permReadDunning}, {ID: "listDunningEmails", HiddenBy: permReadDunning}},
	"GET /dunning-recipients":     opDunningRecipients,
	"GET /dunning-recipients/new": opDunningRecipientNew,
	"POST /dunning-recipients/new": append([]Operation{{ID: "createDunningRecipient", HiddenBy: permRunDunning, HumanOnly: true},
		{ID: "listBusinessPartners", Lookup: true}, opPickList}, opDunningRecipientNew...),
	"GET /dunning-recipients/{id}/change": opDunningRecipients,
	"POST /dunning-recipients/{id}/change": append([]Operation{{ID: "updateDunningRecipient", HiddenBy: permRunDunning, HumanOnly: true}},
		opDunningRecipients...),
}

// dunningLetter is a notice written out as its letter. Reading it sends
// nothing. A run or a notice that is no id, or that the API does not
// give, is not found.
func (s *Server) dunningLetter(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	notice, noticeErr := uuid.Parse(r.PathValue("notice"))
	if err != nil || noticeErr != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.GetDunningLetter(r.Context(), gen.GetDunningLetterParams{ID: id, NoticeID: notice})
	l, ok := res.(*gen.DunningLetter)
	if !ok {
		s.noCollectionDocument(w, r, p, m, "getDunningLetter", res, err, i18n.DunMailLetterTitle, ui.DunningPath)
		return
	}
	s.render(w, r, http.StatusOK, ui.DunningLetterPage(s.page(i18n.DunMailLetterTitle, ui.DunningPath, p, m), ui.DunningLetter{
		Run: dunningRunPath(id), Customer: l.CustomerNumber, Level: l.Level, Language: l.Language, Source: labelOf(dunningLetterSources, l.Source),
		Subject: l.Subject, Body: l.Body}))
}

// sendDunningRun e-mails a confirmed run's notices (sendDunningRun), with
// the run's ETag as If-Match and the form's idempotency key. Done, the
// run's page says what the API counts of the send; refused, it is
// rendered again, fresh from the API, with the refusal.
func (s *Server) sendDunningRun(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, dunningRunPath(id), i18n.CollectionBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.SendDunningRun(r.Context(), gen.SendDunningRunParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if got, ok := res.(*gen.DunningRunSentHeaders); ok {
		sent := got.Response
		s.showDunningRun(w, r, p, m, id, http.StatusOK, nil, nil, &ui.DunningSent{Queued: sent.Queued, Requeued: sent.Requeued, Pending: sent.Pending,
			Sent: sent.Sent, Failed: sent.Failed, Withdrawn: sent.Withdrawn, NoAddress: sent.NoAddress})
		return
	}
	if prob, show := s.refusal(w, r, p, "sendDunningRun", res, err); show {
		s.showDunningRun(w, r, p, m, id, int(prob.Status), explainIn(i18n.CollectionProblems, i18n.DunMailSendRefused, prob, m), nil, nil)
	}
}

// dunningEmails is a run's notices as e-mails, by customer number as the
// API orders them, under the run's company, key date and status: with
// getCurrentPrincipal three calls (ADR-0052 §10: six).
func (s *Server) dunningEmails(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.GetDunningRun(r.Context(), gen.GetDunningRunParams{ID: id})
	got, ok := res.(*gen.GetDunningRunOKHeaders)
	if !ok {
		s.noCollectionDocument(w, r, p, m, "getDunningRun", res, err, i18n.DunMailEmailsTitle, ui.DunningPath)
		return
	}
	run, q := got.Response, r.URL.Query()
	list := func(v url.Values) string { return ui.DunningEmailsFor(id.String(), v) }
	l := ui.DunningEmailList{Header: dunningHeader(run), Run: dunningRunPath(id),
		Tabs:       statusTabsOf(list, q, dunningEmailTabs, dunningEmailStatuses, i18n.InvoicesStatusAll),
		Recipients: dunningRecipientsOf(run.LegalEntityID)}
	params := gen.ListDunningEmailsParams{ID: id, PageSize: gen.NewOptInt32(collectionPageSize)}
	setString(&params.Status, q.Get(ui.FieldStatus))
	setString(&params.PageToken, q.Get(ui.FieldPage))
	status := http.StatusOK
	eres, err := s.API.ListDunningEmails(r.Context(), params)
	if page, ok := eres.(*gen.DunningEmailPage); ok {
		l.Rows, l.More = dunningEmailRows(page.Items, run, m), nextList(list, q, page.NextPageToken)
	} else {
		prob, show := s.refusal(w, r, p, "listDunningEmails", eres, err)
		if !show {
			return
		}
		l.Refusal, status = explainIn(i18n.CollectionProblems, i18n.DunMailEmailsRefused, prob, m), int(prob.Status)
	}
	s.render(w, r, status, ui.DunningEmails(s.page(i18n.DunMailEmailsTitle, ui.DunningPath, p, m), l))
}

// dunningRecipientsOf is the addresses' list of the company.
func dunningRecipientsOf(company uuid.UUID) string {
	return ui.DunningRecipientsFor(url.Values{ui.FieldCompany: {company.String()}})
}

// dunningEmailRows are a page of the run's notices as e-mails, each with
// the way to its letter and, where the customer has no address, to the
// form that adds one for a person who may.
func dunningEmailRows(items []gen.DunningEmail, run gen.DunningRun, m me) []ui.DunningEmailRow {
	out := make([]ui.DunningEmailRow, 0, len(items))
	for _, e := range items {
		row := ui.DunningEmailRow{Customer: e.CustomerNumber, Level: e.Level, Status: labelOf(dunningEmailStatuses, e.Status),
			Recipient: e.Recipient.Or(""), Language: e.Language.Or(""), Attempts: e.Attempts, Next: instantOf(e.NextAttemptAt), SentAt: instantOf(e.SentAt),
			LastError: e.LastError.Or(""), Letter: ui.DunningLetterPath(run.ID.String(), e.DunningNoticeID.String())}
		if e.Status == "no_address" && m.may(permRunDunning) {
			row.Add = ui.DunningRecipientNewFor(url.Values{ui.FieldCompany: {run.LegalEntityID.String()}, ui.FieldCollCustomer: {e.CustomerNumber}})
		}
		out = append(out, row)
	}
	return out
}
