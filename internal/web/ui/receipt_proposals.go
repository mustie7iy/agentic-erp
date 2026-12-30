package ui

import (
	"net/url"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Receipt proposals (ADR-0063 As built V008; lanes scrfin and j2): how the
// matching rules, or the receipt matching agent for a receipt they leave
// unmatched, would apply the receipts that wait, each proposal the
// customer and the open items a receipt pays. Their list by status with
// the run that makes them, and a proposal's page with its items and its
// two decisions: accept, which applies the receipt, and reject. Every
// figure, the rule's reason and the confidence class are the API's. A
// proposal's origin is its rule's tag; the assistant's page also names the
// agent and links its session.

// The proposals' addresses and the verbs under them.
const (
	ReceiptProposalsPath  = "/receipt-proposals"
	ReceiptProposalsRun   = "propose"
	ReceiptProposalAccept = "accept"
	ReceiptProposalReject = "reject"
	// ReceiptProposalsAll is the status tab of every proposal; without a
	// status the list is the open ones.
	ReceiptProposalsAll  = "all"
	ReceiptProposalsOpen = "open"
	rcptPropFilter       = "receipt-proposals-company"
	rcptPropRunID        = "receipt-proposals-run"
	rcptPropAcceptID     = "receipt-proposal-accept"
	rcptPropRejectID     = "receipt-proposal-reject"
)

// ReceiptProposalPath is a proposal's page.
func ReceiptProposalPath(id string) string { return ReceiptProposalsPath + "/" + id }

// ReceiptProposalsFor is the list's address with its query.
func ReceiptProposalsFor(q url.Values) string { return listPath(ReceiptProposalsPath, q) }

// ReceiptProposalRow is one proposal in the list: its receipt by its
// entry's number, the payer, the rule that found the items and its
// confidence class, and the receipt's amount.
type ReceiptProposalRow struct {
	Path, Company, Receipt   string
	Created                  time.Time
	Status, Rule, Confidence Label
	Payer                    PartyName
	Amount                   Money
}

// ReceiptProposalRunForm is the run of the matching rules over a
// company's waiting receipts: the companies to choose from on the
// proposals' list, with what is wrong with the choice; on the receipts'
// list, which is one company's, none, and Company is sent hidden. Both
// send the form's own key.
type ReceiptProposalRunForm struct {
	CSRF, Key, Company string
	Companies          []Option
	Error              i18n.Key
}

// ReceiptProposalRan is what a run just did, as the API answered it.
type ReceiptProposalRan struct {
	Receipts, Proposals, Superseded int
}

// ReceiptProposalList is the proposals' list: its status tabs, the
// company filter, a page of proposals, the run for a person who may
// propose, what a run just did or why the API refused it, the way to the
// receipts that wait, and a filter that is not valid or the API's
// refusal of the list.
type ReceiptProposalList struct {
	Tabs       []StatusTab
	Status     string
	Companies  []Option
	Rows       []ReceiptProposalRow
	More       string
	Run        *ReceiptProposalRunForm
	Ran        *ReceiptProposalRan
	RunRefusal *Refusal
	Unapplied  string
	Invalid    bool
	Refusal    *Refusal
}

// ReceiptProposals is the list on the list template.
func ReceiptProposals(s Shell, l ReceiptProposalList) templ.Component {
	return Screen(s, receiptProposalsPage(l))
}

// receiptProposalsPage fills the list: what a run did and its refusal
// first, then the run, the page's primary action.
func receiptProposalsPage(l ReceiptProposalList) ds.ListPage {
	header := ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.ArReceiptTitle), Href: ArReceiptsPath}, {Label: ds.M(i18n.RcptPropTitle)}},
		Title: ds.M(i18n.RcptPropTitle), Sub: ds.M(i18n.RcptPropLead), Tabs: statusTabs(i18n.RcptPropTabs, l.Tabs)}
	if l.Unapplied != "" {
		header.Actions = ds.Button{Label: ds.M(i18n.ArReceiptUnappliedLink), Href: l.Unapplied}
	}
	var notices []templ.Component
	if l.Ran != nil {
		notices = append(notices, ds.Message{Tone: ds.Success, ID: "receipt-proposals-ran", Title: ds.M(i18n.RcptPropRanTitle),
			Body: ds.M(i18n.RcptPropRan, l.Ran.Receipts, l.Ran.Proposals, l.Ran.Superseded)})
	}
	if l.RunRefusal != nil {
		notices = append(notices, RefusalMessage(*l.RunRefusal))
	}
	if l.Run != nil {
		notices = append(notices, ds.Card{Body: ReceiptProposalRun(*l.Run, true)})
	}
	p := ds.ListPage{Header: header, Filters: companyFilter(ReceiptProposalsPath, rcptPropFilter, l.Companies, []ds.Hidden{{Name: FieldStatus, Value: l.Status}})}
	switch {
	case l.Invalid:
		notices = append(notices, ds.Message{Tone: ds.Danger, Title: ds.M(i18n.RcptPropRefused), Body: ds.M(i18n.FilterInvalid)})
	case l.Refusal != nil:
		notices = append(notices, RefusalMessage(*l.Refusal))
	default:
		p.Table = receiptProposalsTable(l)
	}
	p.Notice = ds.Group(notices...)
	return p
}

// ReceiptProposalRun is the run's form: a real form posting the CSRF
// token and its own key, the company chosen or, without a choice, sent
// hidden. primary marks it the page's one primary action, which it is on
// the proposals' list and not on the receipts'.
func ReceiptProposalRun(f ReceiptProposalRunForm, primary bool) ds.ActionForm {
	form := ds.ActionForm{ID: rcptPropRunID, Action: ReceiptProposalsPath + "/" + ReceiptProposalsRun, CSRF: f.CSRF,
		Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}}, Title: ds.M(i18n.RcptPropRunTitle), Help: ds.M(i18n.RcptPropRunHint),
		Submit: ds.Button{Label: ds.M(i18n.RcptPropRunButton), Submit: true, Attrs: templ.Attributes{"id": rcptPropRunID + "-button"}}}
	if primary {
		form.Submit.Kind = ds.Primary
	}
	if f.Companies == nil {
		form.Hidden = append(form.Hidden, ds.Hidden{Name: FieldCompany, Value: f.Company})
		return form
	}
	form.Fields = []ds.Field{msgError(ds.Field{Kind: ds.SelectField, ID: rcptPropRunID + "-company", Name: FieldCompany, Label: ds.M(i18n.InvoiceCompany),
		Required: true, Options: append([]ds.Option{{Value: "", Label: ds.M(i18n.ScrChooseCompany)}}, options(f.Companies)...)}, f.Error)}
	return form
}

// receiptProposalsTable is a page of proposals, the newest first.
func receiptProposalsTable(l ReceiptProposalList) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.RcptPropTitle),
		Columns: columns([]i18n.Key{i18n.RcptPropCreated, i18n.RcptPropStatus, i18n.InvoiceCompany, i18n.RcptPropReceipt, i18n.RcptPropPayer,
			i18n.RcptPropRule, i18n.RcptPropConfidence, i18n.RcptPropAmount}, i18n.RcptPropAmount),
		Empty: ds.Empty{Icon: "money-hand", Title: ds.M(i18n.RcptPropEmpty)}, Pagination: ds.Pagination{Next: l.More}}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Date(r.Created.UTC()), rcptPropStatus(r.Status), party(r.Company),
			ds.Code(r.Receipt), partyCell(r.Payer), rcptPropRule(r.Rule), rcptPropConfidence(r.Confidence), money(r.Amount)}})
	}
	return t
}

// rcptPropTones are the tones of the statuses the catalog names: an open
// proposal waits for a person; a superseded one is neutral.
var rcptPropTones = map[string]string{"open": ds.Warning, "accepted": ds.Success, "rejected": ds.Danger}

// rcptPropConfidenceTones are the tones of the rules' confidence classes;
// the word says the class.
var rcptPropConfidenceTones = map[string]string{"high": ds.Success, "medium": ds.Info, "low": ds.Warning}

// rcptPropStatus is a proposal's status in its words.
func rcptPropStatus(l Label) ds.Tag { return labelTag(l, rcptPropTones[l.Raw]) }

// rcptPropRule is the rule that found a proposal's items, in its words.
func rcptPropRule(l Label) ds.Tag { return labelTag(l, ds.Neutral) }

// rcptPropConfidence is the rule's confidence class, in its words.
func rcptPropConfidence(l Label) ds.Tag { return labelTag(l, rcptPropConfidenceTones[l.Raw]) }

// ReceiptProposalItem is an open item a proposal names: its entry by
// number (and page, where the person may open it), its year and line,
// and what was open of it when it was proposed.
type ReceiptProposalItem struct {
	Number, Entry string
	Year, Line    int32
	Amount        Money
}

// ReceiptProposalDecide are a proposal's two decisions, sent at the
// version the page was read at: the accept's form and key, the posting
// date typed and what is wrong with it; the reject's, with its reason.
type ReceiptProposalDecide struct {
	CSRF, ETag             string
	Accept, Reject         string
	AcceptKey, RejectKey   string
	Date, Reason           string
	DateError, ReasonError i18n.Key
}

// ReceiptProposalDoc is a proposal's page: the receipt it is for (its
// entry's number and page, the statement line that posted it), the
// customer, the rule's tag, confidence and reason, its items, how it was
// decided (the incoming payment that applied the receipt, or the reason
// of its rejection), the agent that proposed it and its session, when one
// did, the notice of what was just done, the API's refusal,
// and its decisions while it is open, for a person who may decide.
type ReceiptProposalDoc struct {
	Company, Reason          string
	Status, Rule, Confidence Label
	Customer                 PartyName
	CustomerPath             string
	Receipt, ReceiptPath     string
	Statement, StatementRef  string
	StatementLine            int32
	Amount                   Money
	Created                  time.Time
	Items                    []ReceiptProposalItem
	Payment, PaymentPath     string
	Agent                    *Name
	SessionPath              string
	DecisionReason           string
	DecidedAt                *time.Time
	DecidedBy                *Name
	Unapplied                string
	Done                     i18n.Key
	Refusal                  *Refusal
	Decide                   *ReceiptProposalDecide
}

// ReceiptProposal is a proposal's page on the document template.
func ReceiptProposal(s Shell, d ReceiptProposalDoc) templ.Component {
	return Screen(s, receiptProposalDocument(d))
}

// receiptProposalDocument fills the document: the decisions first, the
// accept the page's one primary action.
func receiptProposalDocument(d ReceiptProposalDoc) ds.DocumentPage {
	var notices []templ.Component
	if d.Done != "" {
		notices = append(notices, ds.Message{Tone: ds.Success, ID: "receipt-proposal-done", Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(d.Done)})
	}
	if d.Refusal != nil {
		notices = append(notices, RefusalMessage(*d.Refusal))
	}
	if d.Status.Raw == "superseded" {
		notices = append(notices, ds.Message{Tone: ds.Warning, ID: "receipt-proposal-superseded", Title: ds.M(i18n.RcptPropStatusSuperseded),
			Body: ds.M(i18n.RcptPropSupersededNote)})
	}
	var body []templ.Component
	if f := d.Decide; f != nil {
		body = append(body, ds.Decisions{Label: ds.M(i18n.RcptPropDecisions), Forms: []ds.ActionForm{rcptPropAcceptForm(*f), rcptPropRejectForm(*f)}})
	}
	body = append(body, ds.Card{Title: ds.M(i18n.RcptPropFacts), Body: ds.Facts{Rows: true, Items: receiptProposalFacts(d)}})
	body = append(body, journalLinks(journalLink{d.PaymentPath, i18n.RcptPropPaymentLink}, journalLink{d.ReceiptPath, i18n.ArReceiptReceiptLink},
		journalLink{d.Statement, i18n.ArReceiptStatementLink}, journalLink{d.SessionPath, i18n.RcptPropSessionLink},
		journalLink{d.Unapplied, i18n.ArReceiptUnappliedLink})...)
	return ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.ArReceiptTitle), Href: ArReceiptsPath}, {Label: ds.M(i18n.RcptPropTitle), Href: ReceiptProposalsPath},
				{Label: ds.Raw(d.Receipt)}},
			Title: ds.M(i18n.RcptPropDocTitle), Code: d.Receipt, Status: rcptPropStatus(d.Status), Sub: ds.Raw(d.Customer.Number + " " + d.Customer.Name),
			Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.RcptPropAmount), Value: ds.Amount{Value: d.Amount.Amount, Currency: d.Amount.Currency, Large: true}},
				{Label: ds.M(i18n.RcptPropCreated), Value: ds.Date(d.Created.UTC())}}}},
		Notice: ds.Group(notices...), Body: ds.Group(body...), Lines: receiptProposalItems(d)}
}

// receiptProposalFacts are the proposal's facts: whose receipt it is, who
// would pay what, how the rule found it and, once decided, how.
func receiptProposalFacts(d ReceiptProposalDoc) []ds.Fact {
	facts := []ds.Fact{
		{Label: ds.M(i18n.InvoiceCompany), Value: party(d.Company)},
		{Label: ds.M(i18n.RcptPropPayer), Value: supplierLink(d.Customer, d.CustomerPath)},
		{Label: ds.M(i18n.RcptPropReceipt), Value: codeLink(d.Receipt, d.ReceiptPath)},
		{Label: ds.M(i18n.ArReceiptUnappliedStatement), Value: arStatementLine(d.Statement, d.StatementRef, d.StatementLine)},
		{Label: ds.M(i18n.RcptPropRule), Value: rcptPropRule(d.Rule)},
		{Label: ds.M(i18n.RcptPropConfidence), Value: rcptPropConfidence(d.Confidence)},
		{Label: ds.M(i18n.RcptPropReason), Value: ds.Data(d.Reason)},
	}
	if d.Agent != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.RcptPropProposedBy), Value: principal(*d.Agent)})
	}
	if d.Payment != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.RcptPropPayment), Value: codeLink(d.Payment, d.PaymentPath)})
	}
	if d.DecisionReason != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.RcptPropDecisionReason), Value: ds.Data(d.DecisionReason)})
	}
	if d.DecidedAt != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.RcptPropDecidedAt), Value: ds.DateTime(d.DecidedAt.UTC())})
	}
	if d.DecidedBy != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.RcptPropDecidedBy), Value: principal(*d.DecidedBy)})
	}
	return facts
}

// receiptProposalItems are the open items the receipt would pay, each
// linked to its entry, with the receipt's amount, which they add up to,
// as the API gives it.
func receiptProposalItems(d ReceiptProposalDoc) *ds.LineItems {
	t := ds.Table{Caption: ds.M(i18n.RcptPropItems),
		Columns: columns([]i18n.Key{i18n.ArReceiptItemEntry, i18n.RcptPropItemYear, i18n.RcptPropItemLine, i18n.RcptPropItemOpen}, i18n.RcptPropItemYear,
			i18n.RcptPropItemLine, i18n.RcptPropItemOpen)}
	for _, it := range d.Items {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{codeLink(it.Number, it.Entry), number(it.Year), number(it.Line), money(it.Amount)}})
	}
	return &ds.LineItems{Table: t, Totals: []ds.Total{{Label: ds.M(i18n.RcptPropAmount), Value: money(d.Amount), Grand: true}}}
}

// rcptPropAcceptForm accepts the proposal, which applies the receipt: its
// text says so, and what follows. It is the page's one primary action.
func rcptPropAcceptForm(f ReceiptProposalDecide) ds.ActionForm {
	form := ds.ActionForm{ID: rcptPropAcceptID, Action: f.Accept, CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.AcceptKey),
		Title: ds.M(i18n.RcptPropAcceptButton), Help: ds.M(i18n.RcptPropAcceptHelp), Fields: []ds.Field{rcptPropAcceptDate(f)}}
	form.Submit = ds.Button{Label: form.Title, Kind: ds.Primary, Submit: true, Attrs: templ.Attributes{"id": rcptPropAcceptID + "-button"}}
	return form
}

// rcptPropAcceptDate is the day the accepted proposal's payment is
// posted on: optional, the company's today when left empty.
func rcptPropAcceptDate(f ReceiptProposalDecide) ds.Field {
	return msgError(ds.Field{Kind: ds.DateField, ID: rcptPropAcceptID + "-date", Name: FieldPostingDate, Label: ds.M(i18n.RcptPropAcceptDate),
		Help: ds.M(i18n.RcptPropAcceptDateHint), Value: f.Date, Optional: true}, f.DateError)
}

// rcptPropRejectForm rejects the proposal with the reason the API
// requires; nothing is posted.
func rcptPropRejectForm(f ReceiptProposalDecide) ds.ActionForm {
	field := commentField(rcptPropRejectID+"-text", i18n.RcptPropRejectReason, i18n.RcptPropRejectReasonHint, f.Reason, f.ReasonError)
	field.Required = true
	return ds.ActionForm{ID: rcptPropRejectID, Action: f.Reject, CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.RejectKey),
		Title: ds.M(i18n.RcptPropRejectButton), Help: ds.M(i18n.RcptPropRejectHelp), Fields: []ds.Field{field},
		Submit: ds.Button{Label: ds.M(i18n.RcptPropRejectButton), Submit: true, Attrs: templ.Attributes{"id": rcptPropRejectID + "-button"}}}
}

// arUnappliedActions are a waiting receipt's ways on: the form that
// applies it, for a person who may, and its open proposal; the dash
// without either.
func arUnappliedActions(r ArUnappliedRow) templ.Component {
	var ways ds.Actions
	if r.Apply != "" {
		ways = append(ways, ds.Link{Label: ds.M(i18n.ArReceiptApply), Href: r.Apply})
	}
	if r.Proposal != "" {
		ways = append(ways, ds.Link{Label: ds.M(i18n.RcptPropOpenLink), Href: r.Proposal})
	}
	if ways == nil {
		return none
	}
	return ways
}

// arUnappliedProposals puts the proposals on the receipts' list: the way
// to the company's proposals in its header and, for a person who may, the
// run that proposes matches before what the page says.
func arUnappliedProposals(p *ds.ListPage, l ArUnappliedList) {
	if l.Proposals != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.RcptPropTitle), Href: l.Proposals, Attrs: templ.Attributes{"id": "arunapplied-proposals"}}
	}
	if l.Run == nil {
		return
	}
	run := ds.Card{Body: ReceiptProposalRun(*l.Run, false)}
	if p.Notice == nil {
		p.Notice = run
		return
	}
	p.Notice = ds.Group(run, p.Notice)
}

// arReceiptProposalNote says, on the form that applies a receipt, that
// the receipt has an open proposal, and links it.
func arReceiptProposalNote(receipt *ArUnappliedRow) []templ.Component {
	if receipt == nil || receipt.Proposal == "" {
		return nil
	}
	return []templ.Component{ds.Message{Tone: ds.Info, ID: "arreceipt-proposal", Title: ds.M(i18n.RcptPropNoteTitle), Body: ds.M(i18n.RcptPropNote),
		Items: []ds.Link{{Label: ds.M(i18n.RcptPropOpenLink), Href: receipt.Proposal}}}}
}
