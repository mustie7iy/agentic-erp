package ui

import (
	"bytes"
	"net/url"
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// journalComponents are the manual journal entry screens' components
// (T73h), with the variants their branches need.
func journalComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"Parked":             Parked(signedIn(), parkedList(true)),
		"parked plain":       parkedListPage(parkedList(false)),
		"parked invalid":     parkedListPage(ParkedList{Invalid: true}),
		"parked refused":     parkedListPage(ParkedList{Refusal: &r}),
		"parked empty":       parkedListPage(ParkedList{Entries: "/journal/entries"}),
		"Entries":            Entries(signedIn(), entryList(true)),
		"entries plain":      entriesPage(entryList(false)),
		"entries invalid":    entriesPage(EntryList{Invalid: true}),
		"entries refused":    entriesPage(EntryList{Refusal: &r}),
		"entries empty":      entriesPage(EntryList{}),
		"Entry":              Entry(signedIn(), entryPage(true)),
		"entry plain":        entryDocument(entryPage(false)),
		"entry read only":    entryDocument(EntryPage{Number: "1", Why: i18n.EntryNotYours}),
		"codeOrNone":         codeOrNone(""),
		"ParkedEntry":        ParkedEntry(signedIn(), parkedPage(true)),
		"parked entry plain": parkedDocument(parkedPage(false)),
		"EntryFormPage":      EntryFormPage(signedIn(), entryForm(true)),
		"entry form new":     entryFormPage(entryForm(false)),
		"entry form no co":   entryFormPage(EntryForm{Back: "/journal"}),
		"EntryFormView":      EntryFormView(entryForm(true)),
		"EntryLines":         EntryLines(entryForm(true)),
		"RefusedItem":        RefusedItem(FieldRefusal{Field: i18n.EntryLineCostCenter, Reason: "not_allowed"}),
		"refused item whole": RefusedItem(FieldRefusal{Reason: "unbalanced"}),
		"entry form full":    EntryFormView(fullEntryForm()),
		"EntryLinesSwap":     EntryLinesSwap(fullEntryForm()),
	}
}

// parkedRow is a parked entry of the list: an agent's proposal with
// everything, or plain.
func parkedRow(full bool) ParkedRow {
	r := ParkedRow{Path: "/journal/parked/1", Status: Label{Raw: "frozen"}, DocType: "SA", Posting: day, Lines: 2, CreatedBy: Name{Text: "Avery"},
		Created: day}
	if full {
		r.Company, r.Header, r.Debits, r.Unowned = "Acme GmbH", "Accrual", &Money{Amount: "10.00", Currency: "EUR"}, true
		r.Status, r.CreatedBy = Label{Key: i18n.ParkedStatusParked}, Name{Text: "Matcher", Agent: true}
	}
	return r
}

// parkedList is the list: everything, or a page of one entry.
func parkedList(full bool) ParkedList {
	if !full {
		return ParkedList{Rows: []ParkedRow{parkedRow(false)}}
	}
	return ParkedList{Tabs: []StatusTab{{Label: i18n.InvoicesStatusAll, Path: "/journal", Current: true}}, Kinds: []StatusTab{{Label: i18n.ParkedKindAgent,
		Path: "/journal?created_by_kind=agent"}}, Rows: []ParkedRow{parkedRow(true), parkedRow(false)}, More: "/journal?page=t", New: "/journal/new",
		Entries: "/journal/entries"}
}

// entryRow is a posted entry of the journal: a reversed one with
// everything, or a plain reversal.
func entryRow(full bool) EntryRow {
	r := EntryRow{Path: "/journal/entries/1", Number: "100001", DocType: "SA", Posting: day, Source: Label{Raw: "treasury"}, Reversal: true}
	if full {
		r.Header, r.Debits, r.Source, r.Reversed, r.Reversal = "Accrual", &Money{Amount: "10.00", Currency: "EUR"}, Label{Key: i18n.SourceLedger}, true, false
	}
	return r
}

// entryList is the journal: everything, or a page of one entry.
func entryList(full bool) EntryList {
	if !full {
		return EntryList{Rows: []EntryRow{entryRow(false)}}
	}
	options := []Option{{Value: "c1", Text: "Acme", Selected: true}}
	return EntryList{Filters: EntryFilters{Companies: options, Ledgers: options, CostCenters: []Option{{Value: "cc1", Text: "CC100"}}, ProfitCenters: options,
		Number: "1", From: "x", FromError: i18n.FilterDateInvalid}, Rows: []EntryRow{entryRow(true), entryRow(false)}, More: "/journal/entries?page=t"}
}

// journalLine is a line: posted with everything, or a parked one plain.
func journalLine(full bool) JournalLine {
	l := JournalLine{No: 1, Account: "520000 Office Supplies", Amount: Money{Amount: "10.00", Currency: "EUR"}}
	if full {
		l.AmountLC, l.CostCenter, l.ProfitCenter, l.Segment, l.Partner, l.TaxCode, l.Text = &Money{Amount: "10.00", Currency: "EUR"}, "CC100", "PC10",
			"SEG1", "p1", "V1", "Paper"
	}
	return l
}

// entryPage is a posted entry: with everything, or plain.
func entryPage(full bool) EntryPage {
	h := EntryHeader{Ledger: "0L", Year: 2026, Period: 3, DocType: "SA", DocDate: day, Posting: day, Currency: "EUR", Local: "EUR", Group: "EUR",
		RateLC: "1", RateGC: "1", Source: Label{Raw: "treasury"}, PostedBy: Name{Text: "Avery"}, PostedAt: day}
	if !full {
		return EntryPage{Number: "100001", Header: h, Lines: []JournalLine{journalLine(false)}, Back: "/journal/entries"}
	}
	r := refusal()
	h.Company, h.TaxDate, h.Reference, h.Header, h.Debits = "Acme GmbH", &day, "R1", "Accrual", &Money{Amount: "10.00", Currency: "EUR"}
	h.Parked, h.ReversalOf, h.ReversedBy = "/journal/parked/1", "/journal/entries/2", "/journal/entries/3"
	return EntryPage{Number: "100001", Header: h, Lines: []JournalLine{journalLine(true)}, Reverse: &ReverseForm{Action: "/x"}, Done: i18n.EntryDoneReversed,
		Refusal: &r, Back: "/journal/entries", Audit: "/reports/audit?object_id=1"}
}

// linesUpload is the upload of an entry's lines: refused with its rows
// and more, or plain.
func linesUpload(failed bool) LinesUpload {
	u := LinesUpload{Action: "/x", CSRF: "c", ETag: `"1"`, Key: "k"}
	if failed {
		u.FileError, u.Again, u.More = i18n.CSVFileNeeded, true, 3
		u.Rows = []RowError{{Row: 2, Column: "account", Error: i18n.EntryAccountUnknown}}
	}
	return u
}

// parkedPage is a parked entry: an agent's proposal with every decision,
// or a plain one with nothing to do.
func parkedPage(full bool) ParkedPage {
	h := ParkedHeader{Status: Label{Key: i18n.ParkedStatusPending}, DocType: "SA", DocDate: day, Posting: day, Currency: "EUR", CreatedBy: Name{Text: "A"},
		Created: day, Owner: &Name{Text: "Avery"}}
	if !full {
		return ParkedPage{Header: h, Lines: []JournalLine{journalLine(false)}, Back: "/journal"}
	}
	r := refusal()
	h.Company, h.TaxDate, h.Reference, h.Header, h.Debits, h.Owner = "Acme GmbH", &day, "R1", "Accrual", &Money{Amount: "10.00", Currency: "EUR"}, nil
	return ParkedPage{Header: h, Lines: []JournalLine{journalLine(true)}, Edit: "/journal/parked/1/edit", Upload: new(linesUpload(true)),
		Actions: []ParkedForm{{Verb: ParkedPost, Action: "/x"}}, Why: i18n.ParkedWaits, TakeOn: true, Approval: "/approvals/1",
		Journal: "/journal/entries/1", Done: i18n.ParkedDonePosted, Refusal: &r, Back: "/journal", Audit: "/reports/audit?object_id=1"}
}

// lineInput2 is a line of the form: with every error and refusal, focused
// as just added, or plain.
func lineInput2(failed bool) LineInput {
	l := LineInput{No: 1, Account: "520000", Amount: "10.00"}
	if failed {
		l.Errors = map[string]i18n.Key{FieldLineAccount: i18n.EntryAccountUnknown, FieldLineAmount: i18n.EntryAmountInvalid}
		l.Refused, l.Focus = []FieldRefusal{{Field: i18n.EntryLineCostCenter, Reason: "not_allowed"}, {Reason: "unbalanced"}}, true
	}
	return l
}

// entryForm is the form: a change with everything, or a new entry.
func entryForm(edit bool) EntryForm {
	f := EntryForm{Action: "/journal/new", CSRF: "c", Key: "k", Companies: []Option{{Value: "c1", Text: "Acme", Selected: true}}, DocType: "SA",
		Lines: []LineInput{lineInput2(false), {No: 2}}, Accounts: []Option{{Value: "520000", Text: "520000 Office Supplies"}}, Back: "/journal"}
	if edit {
		r := refusal()
		f.Edit, f.ETag, f.Company, f.Companies, f.Refusal = true, `"1"`, "Acme GmbH", nil, &r
		f.Errors = map[string]i18n.Key{FieldDocType: i18n.EntryDocTypeInvalid}
		f.Lines[0] = lineInput2(true)
	}
	return f
}

// fullEntryForm is a new entry's form with everything T73h2 added: its
// company changed, its currency's company and errors, its ledgers, its
// totals with lines not counted, the post and a file with wrong rows.
func fullEntryForm() EntryForm {
	f := entryForm(false)
	f.FilledFor, f.FilledOn, f.Changed, f.Local, f.CanPost = "c1", "2026-01-01", true, "CAD", true
	f.Errors = map[string]i18n.Key{FieldCurrency: i18n.ProposeCurrencyInvalid, FieldPostTo: i18n.EntryPostToInvalid}
	f.PostTo = []Option{{}, {Value: PostToLedger + "l1", Text: "0L Leading", Selected: true}, {Value: PostToGroup + "ALL", Text: "ALL Every"}}
	f.Totals = EntryTotals{Debits: "10.00", Credits: "9.00", Difference: "1.00", Currency: "CAD", Uncounted: 2}
	f.File = &LinesUpload{FileError: i18n.CSVFileNeeded, Rows: []RowError{{Row: 2, Column: "amount", Error: i18n.EntryAmountInvalid}}, More: 3, Again: true}
	return f
}

// TestJournalHelpers: each status has its colour, the cancellation and
// the withdrawal alone need a reason, the paths drop empty values, the
// form's lines are named, valued, suggested and focused as they should
// be, and none of several options chosen is any.
func TestJournalHelpers(t *testing.T) {
	if !ParkedRequires(ParkedCancel) || !ParkedRequires(ParkedWithdraw) || ParkedRequires(ParkedPost) {
		t.Error("ParkedRequires: a cancellation and a withdrawal need their reason, a post none")
	}
	if got := markup(t, reversalTag(true, false)); !strings.Contains(got, "Reversed") || !strings.Contains(got, "erp-tag") {
		t.Errorf("a reversed entry's tag: got %s", got)
	}
	if got := markup(t, reversalTag(false, false)); strings.Contains(got, "erp-tag") {
		t.Errorf("an entry neither reversed nor a reversal: got %s, want the dash", got)
	}
	wrong := entryForm(false)
	wrong.CompanyError = i18n.ProposeCompanyNeeded
	if got := markup(t, entryFormPage(wrong)); !strings.Contains(got, `<span class="erp-error" id="entry-company-error">`) {
		t.Errorf("a company not chosen: got %s, want its error under the choice", got)
	}
	if got := JournalFor(url.Values{"status": {""}}); got != JournalPath {
		t.Errorf("JournalFor: got %q", got)
	}
	if got := EntriesFor(url.Values{"ledger_id": {"l1"}}); got != "/journal/entries?ledger_id=l1" {
		t.Errorf("EntriesFor: got %q", got)
	}
	if got := LineFieldLabel("cost_center_id"); got != i18n.EntryLineCostCenter {
		t.Errorf("LineFieldLabel: got %q", got)
	}
	if got := LineFieldLabel("cost_center_code"); got != "" {
		t.Errorf("LineFieldLabel of a field the form has not: got %q", got)
	}
	if got := ItemFieldLabel("purchase_order_id"); got != "" {
		t.Errorf("ItemFieldLabel of a field the invoice's change has not: got %q", got)
	}
	l := LineInput{No: 2, Account: "a", Amount: "b", CostCenter: "c", ProfitCenter: "d", Segment: "e", Partner: "f", TaxCode: "g", TaxArea: "h",
		TaxBase: "i", Quantity: "j", Unit: "k", Text: "l", Focus: true}
	var got []string
	for _, fd := range lineFields {
		got = append(got, lineValue(l, fd.Name))
	}
	if strings.Join(got, "") != "abcdefghijkl" {
		t.Errorf("lineValue: got %v", got)
	}
	if a := lineAttrs("/journal/new", l, FieldLineAccount); a["list"] != "entry-accounts" || a["autofocus"] != true || a["translate"] != "no" {
		t.Errorf("the account's input: got %v", a)
	}
	if a := lineAttrs("/journal/new", LineInput{No: 2}, FieldLineAccount); a["autofocus"] != nil {
		t.Errorf("an account not just added: got %v", a)
	}
	if a := lineAttrs("/journal/new", l, FieldLineAmount); a["inputmode"] != "decimal" || a["hx-target"] != "#entry-totals" ||
		a["hx-vals"] != `{"op":"totals"}` {
		t.Errorf("the amount's input: got %v, want decimal, its change asking the totals again", a)
	}
	for _, name := range []string{FieldLineTaxBase, FieldLineQuantity} {
		if a := lineAttrs("/journal/new", l, name); a["inputmode"] != "decimal" || a["hx-post"] != nil {
			t.Errorf("%s's input: got %v, want decimal, asking nothing", name, a)
		}
	}
	for value, want := range map[string]string{"": "Every ledger the company keeps", PostToLedger + "x": "Ledger 0L Leading", PostToGroup + "G1": "Ledger group 0L Leading", "book:x": "book:x"} {
		if got := postToText(Option{Value: value, Text: "0L Leading"}).String(locale(t)); got != want {
			t.Errorf("the ledgers' choice %q: got %q, want %q", value, got, want)
		}
	}
	if (EntryForm{Lines: make([]LineInput, MaxFormLines)}).CanAdd() {
		t.Error("CanAdd: a full form takes no more lines")
	}
	var out bytes.Buffer
	if err := refusedText(FieldRefusal{Field: i18n.EntryLineSegment, Reason: "mismatch"}).Render(locale(t), &out); err != nil ||
		out.String() != "Segment: refused by the ERP (mismatch)." {
		t.Errorf("refusedText: got %q %v", out.String(), err)
	}
}

// markup is the component's markup in the default locale.
func markup(t *testing.T, c templ.Component) string {
	t.Helper()
	var out bytes.Buffer
	if err := c.Render(locale(t), &out); err != nil {
		t.Fatalf("render: %v", err)
	}
	return out.String()
}

// TestParkedListPage: the parked entries are a list of the design system:
// one primary action, the new entry; each status a tag in its tone, the
// word saying it; an agent's proposal no one owns tagged so; the company
// and the debits columns only where an entry of the page has them; the
// next page by the pagination's link; nothing to do without the
// permissions.
func TestParkedListPage(t *testing.T) {
	for name, tc := range map[string]struct {
		l    Label
		want string
	}{
		"posted":    {Label{Key: i18n.ParkedStatusPosted}, ds.Success},
		"pending":   {Label{Key: i18n.ParkedStatusPending}, ds.Warning},
		"parked":    {Label{Key: i18n.ParkedStatusParked}, ds.Info},
		"rejected":  {Label{Key: i18n.ParkedStatusRejected}, ds.Neutral},
		"cancelled": {Label{Key: i18n.ParkedStatusCancelled}, ds.Neutral},
		"unknown":   {Label{Raw: "frozen"}, ds.Neutral},
	} {
		t.Run(name, func(t *testing.T) {
			if got := parkedTone(tc.l); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
	full := markup(t, parkedListPage(parkedList(true)))
	for _, want := range []string{
		`class="erp-btn erp-btn--primary" href="/journal/new"`, `<span class="erp-tag erp-tag--info">Parked</span>`,
		`<span class="erp-tag erp-tag--info">No one yet: an agent&#39;s proposal</span>`, `<span class="erp-tag">frozen</span>`,
		`<th scope="col">Company</th>`, `<th class="erp-num" scope="col">Debits</th>`, `<bdi class="erp-amount">10.00<small translate="no">EUR</small></bdi>`,
		`href="/journal?page=t"`, `aria-label="Who parked the entries"`, `href="/journal/parked/1"`,
	} {
		if !strings.Contains(full, want) {
			t.Errorf("the list lacks %s", want)
		}
	}
	if n := strings.Count(full, "erp-btn--primary"); n != 1 {
		t.Errorf("primary actions: got %d, want 1", n)
	}
	plain := markup(t, parkedListPage(parkedList(false)))
	for _, not := range []string{"Company", "Debits", "erp-page-actions", "erp-toolbar", "erp-pagination"} {
		if strings.Contains(plain, not) {
			t.Errorf("a page of one plain entry holds %s", not)
		}
	}
}

// TestEntriesPage: the journal is a list of the design system under the
// parked entries: its filters a GET form to its own address, a center's
// choice led by any, chosen unless a center is; a date in error says so
// on its field; a reversed entry and a reversal tagged; the debits a
// column only where an entry of the page has them; and a choice that
// could not be listed not offered.
func TestEntriesPage(t *testing.T) {
	full := markup(t, entriesPage(entryList(true)))
	for _, want := range []string{
		`<form action="/journal/entries" aria-label="Filters" class="erp-filterbar" method="get" role="search">`,
		`<li><a class="erp-link" href="/journal">Manual journal entries</a></li>`,
		`<select class="erp-select" id="entries-cost-center" name="cost_center_id"><option selected value="">Any</option><option value="cc1">CC100</option></select>`,
		`id="entries-profit-center" name="profit_center_id"><option value="">Any</option><option selected value="c1">Acme</option>`,
		`aria-describedby="entries-from-help entries-from-error" aria-invalid="true"`, `name="posting_date_from" translate="no" type="date" value="x"`,
		`<span class="erp-tag">Reversed</span>`, `<span class="erp-tag erp-tag--info">A reversal</span>`, `<th class="erp-num" scope="col">Debits</th>`,
		`<a class="erp-link" href="/journal/entries/1"><bdi class="erp-code" translate="no">100001</bdi></a>`, `href="/journal/entries?page=t"`,
	} {
		if !strings.Contains(full, want) {
			t.Errorf("the journal lacks %s", want)
		}
	}
	plain := markup(t, entriesPage(EntryList{Filters: EntryFilters{To: "y", ToError: i18n.FilterDateInvalid}, Rows: []EntryRow{entryRow(false)}}))
	for _, not := range []string{"entries-company", "entries-ledger", "entries-cost-center", "entries-profit-center", "Debits"} {
		if strings.Contains(plain, not) {
			t.Errorf("a journal whose choices could not be listed holds %s", not)
		}
	}
	if !strings.Contains(plain, `aria-describedby="entries-to-help entries-to-error"`) {
		t.Error("the last day in error is not described by its error")
	}
}

// TestEntryDocument: a posted entry is a document of the design system:
// its number in the header with its key facts and whether it was
// reversed; what was done said as a status and a refusal as an alert; its
// links, those it has; its lines with every amount and its ISO code, a
// credit in parentheses, a code that is none said so; and its reversal a
// form with the CSRF token, the ETag and its key, whose one button is the
// danger kind, or why there is none.
func TestEntryDocument(t *testing.T) {
	ep := entryPage(true)
	ep.Lines = append(ep.Lines, JournalLine{No: 2, Account: "100000 Bank", Amount: Money{Amount: "-10.00", Currency: "EUR"}})
	ep.Reverse = &ReverseForm{Action: "/journal/entries/1/reverse", CSRF: "c", ETag: `"1"`, Key: "k", Date: "d", DateError: i18n.ActionDateInvalid,
		TextError: i18n.EntryTextTooLong}
	full := markup(t, entryDocument(ep))
	for _, want := range []string{
		`Journal entry<bdi class="erp-code" translate="no">100001</bdi><span class="erp-tag">Reversed</span>`,
		`<a class="erp-link" href="/journal/entries">Journal</a>`, `<li aria-current="page">Entry 100001</li>`,
		`<bdi class="erp-amount erp-amount--lg">10.00<small translate="no">EUR</small></bdi>`,
		`class="erp-message erp-message--success" id="entry-done" role="status"`, `role="alert"`,
		`href="/reports/audit?object_id=1"`, `href="/journal/parked/1"`, `href="/journal/entries/2"`, `href="/journal/entries/3"`,
		`<table aria-label="Lines" class="erp-table erp-table--compact">`, `<th class="erp-num" scope="col">In the company&#39;s currency</th>`,
		`<bdi class="erp-amount erp-neg">(10.00)<small translate="no">EUR</small></bdi>`, `<td>None</td>`,
		`<form action="/journal/entries/1/reverse" class="erp-form" method="post" novalidate>`,
		`<input name="csrf_token" type="hidden" value="c"><input name="if_match" type="hidden" value="&#34;1&#34;"><input name="idempotency_key" type="hidden" value="k">`,
		`aria-describedby="reverse-date-help reverse-date-error" aria-invalid="true" class="erp-input" id="reverse-date" name="posting_date"`,
		`id="reverse-text" name="header_text"`, `<button class="erp-btn erp-btn--danger" id="entry-reverse-button" type="submit">`,
	} {
		if !strings.Contains(full, want) {
			t.Errorf("the entry lacks %s", want)
		}
	}
	if strings.Contains(full, "erp-btn--primary") {
		t.Error("the entry has a primary button: its one action is the reversal")
	}
	plain := markup(t, entryDocument(entryPage(false)))
	for _, not := range []string{"erp-tag", "erp-message", "erp-list", "<form", "Company", "Debits", "Tax date", "Reference"} {
		if strings.Contains(plain, not) {
			t.Errorf("a plain entry holds %s", not)
		}
	}
	reversal := entryPage(false)
	reversal.Header.ReversalOf, reversal.Why = "/journal/entries/2", i18n.EntryNotYours
	if got := markup(t, entryDocument(reversal)); !strings.Contains(got, `<span class="erp-tag erp-tag--info">A reversal</span>`) ||
		!strings.Contains(got, "You may read this entry, but not reverse it.") {
		t.Errorf("a reversal another may not reverse: got %s", got)
	}
}

// TestParkedDocument: a parked entry is a document of the design system:
// its status a tag in the header beside its key facts and the way to its
// change; each decision a form with the CSRF token, the ETag, its key and,
// for a withdrawal, the request; the post the page's one primary button,
// the cancellation the danger kind, each reason required and in error
// said on its field; the upload a multipart form whose wrong rows are its
// error summary and which says to choose the file again; an agent's
// proposal said to be taken on; and nothing to do said why.
func TestParkedDocument(t *testing.T) {
	pp := parkedPage(true)
	pp.Actions = []ParkedForm{
		{Verb: ParkedPost, Action: "/journal/parked/1/post", CSRF: "c", ETag: `"1"`, Key: "k1"},
		{Verb: ParkedCancel, Action: "/journal/parked/1/cancel", CSRF: "c", ETag: `"1"`, Key: "k2", Text: "why", TextError: i18n.ActionReasonNeeded},
		{Verb: ParkedWithdraw, Action: "/journal/parked/1/withdraw", CSRF: "c", ETag: `"2"`, Key: "k3", Request: "r1"},
	}
	pp.Upload.Rows = append(pp.Upload.Rows, RowError{Row: 3, Error: i18n.EntryFieldRefused, Reason: "not_allowed"})
	full := markup(t, parkedDocument(pp))
	for _, want := range []string{
		`SA entry of 2026-10-22<span class="erp-tag erp-tag--warning">Waiting for approval</span>`,
		`<a draggable="false" class="erp-btn" href="/journal/parked/1/edit">`, `<dt>Owner</dt><dd>No one yet: an agent&#39;s proposal</dd>`,
		`class="erp-message erp-message--success" id="parked-done" role="status"`, `class="erp-message erp-message--warning" id="parked-take-on"`,
		`href="/approvals/1"`, `href="/journal/entries/1"`, `href="/reports/audit?object_id=1"`,
		`<form action="/journal/parked/1/post" class="erp-form" method="post" novalidate><input name="csrf_token" type="hidden" value="c"><input name="if_match" type="hidden" value="&#34;1&#34;"><input name="idempotency_key" type="hidden" value="k1">`,
		`<button class="erp-btn erp-btn--primary" id="parked-post-button" type="submit">Post the entry</button>`,
		`<button class="erp-btn erp-btn--danger" id="parked-cancel-button" type="submit">`,
		`aria-describedby="parked-cancel-text-help parked-cancel-text-error" aria-invalid="true" aria-required="true" id="parked-cancel-text" name="comment"`,
		`<input name="idempotency_key" type="hidden" value="k3"><input name="approval_request_id" type="hidden" value="r1">`,
		`<button class="erp-btn" id="parked-withdraw-button" type="submit">`, `id="parked-withdraw-text" name="comment"`,
		`<form action="/x" class="erp-form" enctype="multipart/form-data" method="post" novalidate>`,
		`accept=".csv,text/csv" aria-describedby="upload-file-help upload-file-error" aria-invalid="true" class="erp-input" id="upload-file" name="file" type="file"`,
		`Row 2, account: No account of the company&#39;s chart has this number.`, `Row 3: refused by the ERP (not_allowed).`, `3 more rows are to be corrected.`,
		`Choose the file again before you send the form.`, `<button class="erp-btn" id="upload-lines-button" type="submit">`,
		`The entry waits for another person&#39;s approval in the approvals inbox.`,
	} {
		if !strings.Contains(full, want) {
			t.Errorf("the parked entry lacks %s", want)
		}
	}
	if n := strings.Count(full, "erp-btn--primary"); n != 1 {
		t.Errorf("primary buttons: got %d, want the post alone", n)
	}
	if strings.Contains(full, "In the company") {
		t.Error("a parked entry's lines have amounts in the company's currency")
	}
	plain := markup(t, parkedDocument(parkedPage(false)))
	for _, not := range []string{"erp-message", "erp-list", "<form", "erp-page-actions", "Company", "Debits", "Tax date"} {
		if strings.Contains(plain, not) {
			t.Errorf("a plain parked entry holds %s", not)
		}
	}
	if !strings.Contains(plain, `<dt>Owner</dt><dd><bdi translate="no" hx-disable>Avery</bdi></dd>`) {
		t.Error("a plain parked entry does not name its owner")
	}
	others := parkedPage(false)
	others.Why, others.TakeOn = i18n.ParkedOthers, false
	if got := markup(t, parkedDocument(others)); !strings.Contains(got, "Only its owner changes, posts or cancels this entry.") {
		t.Error("an entry of another's does not say why there is nothing to do")
	}
	upload := linesUploadForm(LinesUpload{Action: "/x"})
	if upload.Errors != nil || !upload.Note.Empty() {
		t.Error("an upload not yet tried has errors or says to choose the file again")
	}
}

// TestEntryFormPage: the entry form is a form of the design system. It
// posts the CSRF token, its key and, for a change, the ETag and the
// values as opened, or for a new entry what was filled in; the send is
// its one primary button and its first, so Enter in a field sends the
// entry, the file's button after the others; the company's choice, a
// line's amount, its box and the add ask htmx as before; each line is a
// row of inputs named by line and column, an error said under the line
// and tied to its input, a refusal of the API under it too; the totals
// are a live region; and without a company the page says so in place of
// the form.
func TestEntryFormPage(t *testing.T) {
	full := markup(t, entryFormPage(fullEntryForm()))
	for _, want := range []string{
		`<form action="/journal/new" class="erp-form" id="entry-form" method="post" novalidate><input name="csrf_token" type="hidden" value="c"><input name="idempotency_key" type="hidden" value="k"><input name="filled_for" type="hidden" value="c1"><input name="filled_on" type="hidden" value="2026-01-01">`,
		`<select class="erp-select" hx-post="/journal/new" hx-swap="outerHTML" hx-target="#entry-form" hx-trigger="change" hx-vals="{&#34;op&#34;:&#34;company&#34;}" id="entry-company" name="legal_entity_id">`,
		`class="erp-message erp-message--warning" id="entry-changed"`, `The company&#39;s currency is CAD.`,
		`aria-describedby="entry-currency-help entry-currency-error" aria-invalid="true" class="erp-input erp-input--code" id="entry-currency" name="currency" translate="no"`,
		`<option value="">Every ledger the company keeps</option><option selected value="ledger:l1">Ledger 0L Leading</option><option value="group:ALL">Ledger group ALL Every</option>`,
		`id="entry-postingdate" name="posting_date" translate="no" type="date"`, `id="entry-header" name="header_text"`,
		`<datalist id="entry-accounts"><option value="520000">520000 Office Supplies</option></datalist>`,
		`<section class="erp-edit-lines" id="entry-lines">`, `<th id="entry-lines-r2" scope="row">Line 2</th>`,
		`aria-describedby="entry-lines-help" aria-labelledby="entry-lines-r1 entry-lines-c1" autocomplete="off" class="erp-input erp-input--code" id="line-1-line_account" list="entry-accounts" name="line_account" translate="no" type="text" value="520000"`,
		`hx-post="/journal/new" hx-swap="innerHTML" hx-target="#entry-totals" hx-trigger="change" hx-vals="{&#34;op&#34;:&#34;totals&#34;}" id="line-1-line_amount" inputmode="decimal" name="line_amount"`,
		`<input aria-labelledby="entry-lines-r2 entry-lines-c13" hx-post="/journal/new" hx-swap="outerHTML" hx-target="#entry-lines" hx-trigger="change" id="line-2-line_remove" name="line_remove" type="checkbox" value="2">`,
		`<div aria-live="polite" id="entry-totals">`, `<dt>Difference</dt><dd><bdi class="erp-amount">1.00<small translate="no">CAD</small></bdi></dd>`,
		`2 lines&#39; amounts cannot be read: they are not counted.`,
		`accept=".csv,text/csv" aria-describedby="entry-file-help entry-file-error" aria-invalid="true" class="erp-input" id="entry-file" name="file" type="file"`,
		`Row 2, amount:`, `3 more rows are to be corrected.`, `Choose the file again before you send the form.`,
		`<div class="erp-row" id="entry-buttons"><button class="erp-btn erp-btn--primary" id="entry-send-button" name="op" type="submit" value="send">Park the entry</button><button class="erp-btn" id="entry-post-button" name="op" type="submit" value="post">Post the entry</button><button class="erp-btn erp-btn--subtle" hx-post="/journal/new" hx-swap="outerHTML" hx-target="#entry-lines" id="entry-add-button" name="op" type="submit" value="add">`,
		`<button class="erp-btn" formaction="/journal/new/file" formenctype="multipart/form-data" formmethod="post" id="entry-file-button" type="submit">`,
	} {
		if !strings.Contains(full, want) {
			t.Errorf("a new entry's form lacks %s", want)
		}
	}
	if send, file := strings.Index(full, `id="entry-send-button"`), strings.Index(full, `id="entry-file-button"`); send > file {
		t.Error("the file's button comes before the send: Enter in a field would send the file")
	}
	if n := strings.Count(full, "erp-btn--primary"); n != 1 {
		t.Errorf("primary buttons: got %d, want the send alone", n)
	}
	edit := markup(t, entryFormPage(entryForm(true)))
	for _, want := range []string{
		`<input name="idempotency_key" type="hidden" value="k"><input name="if_match" type="hidden" value="&#34;1&#34;"><input name="was_document_type" type="hidden" value="">`,
		`<input name="was_shown_lines" type="hidden" value="">`, `<dt>Company</dt><dd>Acme GmbH</dd>`, `Save the change</button>`,
		`<li><a class="erp-link" href="/journal">Parked entry</a></li>`, `role="alert"`,
		`aria-describedby="entry-doctype-help entry-doctype-error" aria-invalid="true"`,
		`aria-describedby="entry-lines-help line-1-line_account-error" aria-invalid="true" aria-labelledby="entry-lines-r1 entry-lines-c1" autocomplete="off" autofocus`,
		`<span class="erp-error" id="line-1-line_amount-error">`, `<b>Amount</b> Enter the amount as digits`,
		`Cost center: refused by the ERP (not_allowed).`, `This line: refused by the ERP (unbalanced).`,
	} {
		if !strings.Contains(edit, want) {
			t.Errorf("a change's form lacks %s", want)
		}
	}
	for _, not := range []string{"entry-company", "filled_for", "entry-post-button", "entry-file", "entry-post-to", "entry-changed"} {
		if strings.Contains(edit, not) {
			t.Errorf("a change's form holds %s", not)
		}
	}
	none := markup(t, entryFormPage(EntryForm{Back: "/journal"}))
	if strings.Contains(none, "<form") || !strings.Contains(none, "There is no company you may enter an entry in.") {
		t.Errorf("without a company: got %s", none)
	}
	few := markup(t, EntryLines(EntryForm{Action: "/x", LinesError: i18n.EntryLinesTooFew}))
	if !strings.Contains(few, `<span class="erp-error" id="entry-lines-error">`) || !strings.Contains(few, "An entry has at least two lines.") {
		t.Errorf("too few lines: got %s", few)
	}
	swap := markup(t, EntryLinesSwap(fullEntryForm()))
	for _, want := range []string{`id="entry-lines"`, `<div hx-swap-oob="innerHTML:#entry-totals">`, `<div hx-swap-oob="innerHTML:#entry-buttons"><button`} {
		if !strings.Contains(swap, want) {
			t.Errorf("the lines' swap lacks %s", want)
		}
	}
	if strings.Contains(swap, `id="entry-totals"`) || strings.Contains(swap, "<form") {
		t.Error("the lines' swap holds the totals' region or the form, which stay in the page")
	}
	full100 := fullEntryForm()
	full100.Lines = make([]LineInput, MaxFormLines)
	if strings.Contains(markup(t, entryButtons(full100)), "entry-add-button") {
		t.Error("a full form offers another line")
	}
}
