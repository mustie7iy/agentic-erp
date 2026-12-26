package ui

import (
	"net/url"
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// scrdunComponents are lane scrdun's dunning screens and their parts (a
// run's letters, e-mails and addresses), with the variants their branches
// need: components() takes them in, so TestComponentsRender runs every
// write's error path.
func scrdunComponents() map[string]templ.Component {
	r := refusal()
	companies := []Option{{Value: "c1", Text: "Acme GmbH", Selected: true}}
	said := map[string]FormSaid{FieldDunMailEmail: {Key: i18n.DunMailAddressNeeded}, FieldCollCustomer: {Code: "request.reference_not_found"}}
	return map[string]templ.Component{
		"DunningLetterPage":     DunningLetterPage(signedIn(), dunningLetterView()),
		"dunning run sent":      dunningRunDocument(dunningSentView()),
		"DunningEmails":         DunningEmails(signedIn(), dunningEmailsView()),
		"dunning emails refuse": dunningEmailsPage(DunningEmailList{Header: dunningHeaderView(), Run: "/dunning/r1", Refusal: &r}),
		"DunningRecipients":     DunningRecipients(signedIn(), dunningRecipientsView()),
		"recipients bare":       dunningRecipientsPage(DunningRecipientList{}),
		"recipients invalid":    dunningRecipientsPage(DunningRecipientList{Invalid: true}),
		"recipients refused":    dunningRecipientsPage(DunningRecipientList{Refusal: &r}),
		"DunningRecipientPage": DunningRecipientPage(signedIn(), DunningRecipientForm{Action: DunningRecipientNewPath, CSRF: "c", Key: "k",
			Companies: companies, Values: map[string]string{FieldCollCustomer: "BP1", FieldDunMailEmail: ""}, Errors: said, Refusal: &r}),
		"recipient new fresh": dunningRecipientPage(DunningRecipientForm{Action: DunningRecipientNewPath, CSRF: "c", Key: "k", Companies: companies}),
		"recipient change": dunningRecipientPage(DunningRecipientForm{Edit: true, Action: DunningRecipientSavePath("a1"), CSRF: "c", Key: "k", ETag: `"2"`,
			Customer: "BP1", Company: "Acme GmbH", Values: map[string]string{FieldDunMailEmail: "ap@northwind.example", FieldCompany: "c1",
				FieldCollCustomerID: "p1"}}),
		"recipient barred":  dunningRecipientPage(DunningRecipientForm{Barred: true, Edit: true}),
		"recipient nowhere": dunningRecipientPage(DunningRecipientForm{}),
	}
}

// dunningLetterView is a notice written out as its letter.
func dunningLetterView() DunningLetter {
	return DunningLetter{Run: "/dunning/r1", Customer: "BP1", Level: 2, Language: "en", Source: Label{Key: i18n.DunMailSourceShipped, Raw: "shipped"},
		Subject: "Payment reminder from Acme GmbH (level 2)", Body: "Dear Northwind,\n\n1800000001  INV-1  2026-03-31  91  100.00 EUR"}
}

// dunningSentView is a confirmed run's page after its send: what the API
// counts of it, and the send and the cancellation offered.
func dunningSentView() DunningRunPage {
	return DunningRunPage{Header: dunningHeaderView(), Emails: DunningEmailsPath("r1"), Recipients: DunningRecipientsPath,
		Sent: &DunningSent{Queued: 41, Requeued: 2, Pending: 43, Sent: 155, NoAddress: 3},
		Actions: []DunningAction{{Verb: DunningSend, Action: "/dunning/r1/send", CSRF: "c", ETag: `"3"`, Key: "k"},
			{Verb: DunningCancel, Action: "/dunning/r1/cancel", CSRF: "c", ETag: `"3"`, Key: "k2"}},
		Notices: []DunningNoticeRow{{Customer: "BP1", CustomerName: "Northwind", Level: 1, Letter: DunningLetterPath("r1", "n1")}}}
}

// dunningEmailsView is a run's e-mails: one in each status the catalog
// names and one in a status it does not, a notice without an address
// with the way to add one.
func dunningEmailsView() DunningEmailList {
	row := func(st Label) DunningEmailRow {
		return DunningEmailRow{Customer: "BP1", Level: 1, Status: st, Recipient: "ap@northwind.example", Language: "en", Attempts: 1,
			Letter: DunningLetterPath("r1", "n1")}
	}
	sent, failed, pending := row(Label{Key: i18n.DunMailStatusSent}), row(Label{Key: i18n.DunMailStatusFailed}), row(Label{Key: i18n.DunMailStatusPending})
	sent.SentAt, failed.LastError, pending.Next = &day, "collections.mail_refused", &day
	return DunningEmailList{Header: dunningHeaderView(), Run: "/dunning/r1", Recipients: DunningRecipientsPath, More: "/dunning/r1/emails?page=t",
		Tabs: []StatusTab{{Label: i18n.InvoicesStatusAll, Path: DunningEmailsPath("r1"), Current: true}},
		Rows: []DunningEmailRow{sent, failed, pending, row(Label{Key: i18n.DunMailStatusWithdrawn}), row(Label{Raw: "bounced"}),
			{Customer: "BP2", Level: 2, Status: Label{Key: i18n.DunMailStatusNoAddress}, Letter: DunningLetterPath("r1", "n2"),
				Add: DunningRecipientNewFor(url.Values{FieldCollCustomer: {"BP2"}})}}}
}

// dunningRecipientsView is the addresses' list for a person who may
// write them: an address just added, one of a company without a name the
// person may not change, and a next page.
func dunningRecipientsView() DunningRecipientList {
	return DunningRecipientList{Companies: []Option{{Value: "c1", Text: "Acme GmbH", Selected: true}}, Done: i18n.DunMailRecipientDoneAdded,
		New: DunningRecipientNewPath, More: "/dunning-recipients?page=t",
		Rows: []DunningRecipientRow{{Customer: "BP1", Company: "Acme GmbH", Email: "ap@northwind.example", Changed: day,
			Change: DunningRecipientChangeFor("a1", "c1", "p1")}, {Customer: "BP2", Company: "c2", Email: "pay@southwind.example", Changed: day}}}
}

// TestDunningMailPaths: the lane's addresses.
func TestDunningMailPaths(t *testing.T) {
	for got, want := range map[string]string{
		DunningLetterPath("r1", "n1"):                               "/dunning/r1/notices/n1/letter",
		DunningEmailsFor("r1", url.Values{FieldStatus: {"failed"}}): "/dunning/r1/emails?status=failed",
		DunningRecipientsFor(url.Values{FieldCompany: {"c1"}}):      "/dunning-recipients?legal_entity_id=c1",
		DunningRecipientNewFor(url.Values{FieldCollCustomer: {""}}): "/dunning-recipients/new",
		DunningRecipientChangeFor("a1", "c1", "p1"):                 "/dunning-recipients/a1/change?customer_id=p1&legal_entity_id=c1",
		DunningRecipientSavePath("a1"):                              "/dunning-recipients/a1/change",
		DunningRunPath("r1") + "/" + DunningSend:                    "/dunning/r1/send",
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

// TestDunningMailScreens: the letter's text is data with its line breaks
// kept; the send is the run's one primary action, a fold whose text says
// what is sent before its button sends it, at the run's ETag; its result
// gives the API's counts; an e-mail's status is said in words; and a
// change's form posts the version it was opened with and the company and
// customer it was read by.
func TestDunningMailScreens(t *testing.T) {
	letter := markup(t, dunningLetterDocument(dunningLetterView()))
	if !strings.Contains(letter, "Dear Northwind,\n\n1800000001") || !strings.Contains(letter, "The product&#39;s English letter") {
		t.Errorf("the letter: got its text or its source lost: %s", letter)
	}
	run := markup(t, dunningRunDocument(dunningSentView()))
	for _, want := range []string{`action="/dunning/r1/send"`, `id="run-send-button"`, "erp-btn--primary", `name="if_match" type="hidden" value="&#34;3&#34;"`,
		"written out as its letter", "Queued by this send", ">41<", ">155<", `href="/dunning/r1/emails"`, `href="/dunning/r1/notices/n1/letter"`} {
		if !strings.Contains(run, want) {
			t.Errorf("the run after its send: got no %q", want)
		}
	}
	if strings.Count(run, "erp-btn--primary") != 1 {
		t.Errorf("the run after its send: got %d primary buttons, want 1", strings.Count(run, "erp-btn--primary"))
	}
	emails := markup(t, dunningEmailsPage(dunningEmailsView()))
	for _, want := range []string{"Sent", "Failed", "Waiting to go", "Withdrawn", "No address", "bounced", "collections.mail_refused",
		"ap@northwind.example", `href="/dunning-recipients/new?customer=BP2"`} {
		if !strings.Contains(emails, want) {
			t.Errorf("the e-mails: got no %q", want)
		}
	}
	change := markup(t, dunningRecipientPage(DunningRecipientForm{Edit: true, Action: DunningRecipientSavePath("a1"), CSRF: "c", Key: "k",
		ETag: `"2"`, Customer: "BP1", Company: "Acme GmbH", Values: map[string]string{FieldDunMailEmail: "ap@northwind.example", FieldCompany: "c1",
			FieldCollCustomerID: "p1"}}))
	for _, want := range []string{`action="/dunning-recipients/a1/change"`, `name="csrf_token" type="hidden" value="c"`, `name="if_match" type="hidden" value="&#34;2&#34;"`,
		`name="idempotency_key" type="hidden" value="k"`, `name="legal_entity_id" type="hidden" value="c1"`, `name="customer_id" type="hidden" value="p1"`, `value="ap@northwind.example"`} {
		if !strings.Contains(change, want) {
			t.Errorf("the address's change: got no %q", want)
		}
	}
}
