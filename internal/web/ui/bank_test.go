package ui

import (
	"bytes"
	"net/url"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"golang.org/x/net/html"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// bankComponents are the bank statement screens (T73g) as pages of the
// design system, with the variants their branches need, and what the
// screens not yet moved still take from the bank's legacy markup.
func bankComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"Statements":             Statements(signedIn(), statementList(true)),
		"statements plain":       statementsPage(statementList(false)),
		"statements invalid":     statementsPage(StatementList{Invalid: true}),
		"statements refused":     statementsPage(StatementList{Refusal: &r}),
		"statements empty":       statementsPage(StatementList{Filter: BankFilter{Banks: []Option{}, Companies: []Option{{Value: "c1", Text: "Acme", Selected: true}}}}),
		"upload again":           uploadForm(uploadFixture(false)),
		"Statement":              Statement(signedIn(), statementPage(true)),
		"statement plain":        statementDocument(statementPage(false)),
		"statement no lines":     statementDocument(StatementPage{Why: i18n.StatementReconciledWhy, Done: i18n.StatementDoneRules}),
		"line refused":           lineCard(refusedLine()),
		"match plain":            matchCard(matchInfo(false)),
		"LinePayments":           LinePayments(signedIn(), paymentSearch(true)),
		"search without a form":  PaymentSearchBody(paymentSearch(false)),
		"search refused":         PaymentSearchBody(PaymentSearch{Results: PaymentResults{Refusal: &r}}),
		"search invalid":         PaymentSearchBody(PaymentSearch{Results: PaymentResults{Invalid: i18n.FilterDateInvalid}}),
		"search empty":           PaymentSearchBody(PaymentSearch{}),
		"Reconciliation":         Reconciliation(signedIn(), reconPage(true)),
		"reconciliation plain":   reconDocument(reconPage(false)),
		"reconciliation refused": reconDocument(ReconciliationPage{Refusal: &r}),
		"reconciliation none":    reconDocument(ReconciliationPage{Summary: &ReconSummary{}}),
		"reconciliation invalid": reconDocument(ReconciliationPage{Filters: ReconFilters{Path: "/r", From: "x", FromError: i18n.FilterDateInvalid,
			Statuses: []KeyOption{{Value: "posted", Label: i18n.LineStatusPosted, Selected: true}}}}),
		// Kept for the screens not yet moved (reports, period close).
		"HouseBankItem":        HouseBankItem(HouseBank{Code: "MAIN", Account: "•••• 3000", Currency: "EUR", Company: "Acme", Inactive: true}),
		"house bank plain":     HouseBankItem(HouseBank{Code: "MAIN", Account: "•••• 3000", Currency: "EUR"}),
		"StatementCard":        StatementCard(statementRow(true)),
		"statement card plain": StatementCard(statementRow(false)),
		"StatementStatusTag":   StatementStatusTag(Label{Key: i18n.StatementStatusGap}),
		"statement reconciled": StatementStatusTag(Label{Key: i18n.StatementStatusReconciled}),
		"statement status raw": StatementStatusTag(Label{Raw: "in_review"}),
		"amountOn":             amountOn(Money{Amount: "1.00", Currency: "EUR"}, day),
	}
}

// refusedLine is a line whose forms hold what a person typed and what is
// wrong with it: the posting's date and reason, the match's choice.
func refusedLine() LineView {
	l := lineView(true)
	l.Post = &LineForm{Verb: LinePost, Line: 1, ID: "line-1-post", Action: "/x/post", CSRF: "c", ETag: `"3"`, Key: "k", Text: "t", Date: "d",
		TextError: i18n.LinePostReasonNeeded, DateError: i18n.ActionDateInvalid, Open: true}
	m := manualMatch(true)
	m.LineForm = LineForm{Verb: LineMatch, Line: 1, ID: "line-1-match", Action: "/x/match", CSRF: "c", ETag: `"3"`, Key: "k", Open: true,
		TextError: i18n.ActionReasonNeeded}
	l.Manual = &m
	return l
}

// statementRow is a statement of the list: a gap of a named company, or
// a plain one.
func statementRow(gap bool) StatementRow {
	r := StatementRow{Path: "/bank/statements/1", Ref: "S1", Sequence: "1", Account: "•••• 3000", OpeningDay: day, ClosingDay: day,
		Opening: Money{Amount: "1000.00", Currency: "EUR"}, Closing: Money{Amount: "957.25", Currency: "EUR"}, Lines: 5,
		Status: Label{Key: i18n.StatementStatusImported}, BankReport: "/bank/house-banks/1/reconciliation"}
	if gap {
		r.Bank, r.Company, r.Gap, r.Status = "MAIN", "Acme GmbH", true, Label{Key: i18n.StatementStatusGap}
	}
	return r
}

// uploadFixture is the upload form, with every error when failed.
func uploadFixture(failed bool) UploadForm {
	f := UploadForm{CSRF: "c", Key: "k", Banks: []Option{{Value: "b1", Text: "MAIN", Selected: true}}, Format: "mt940"}
	if failed {
		f.BankError, f.FormatError, f.FileError = i18n.UploadBankNeeded, i18n.UploadFormatNeeded, i18n.UploadFileTooLarge
		return f
	}
	f.Again = true
	return f
}

// statementList is the list: everything, or a page of one statement.
func statementList(full bool) StatementList {
	if !full {
		return StatementList{Rows: []StatementRow{statementRow(false)}}
	}
	r := refusal()
	return StatementList{Banks: []HouseBank{{Code: "MAIN", Account: "•••• 3000", Currency: "EUR", Company: "Acme", Inactive: true}},
		Tabs: []StatusTab{{Label: i18n.InvoicesStatusAll, Path: "/bank", Current: true}}, Filter: BankFilter{Banks: []Option{{Value: "b1", Text: "MAIN"}}},
		Rows: []StatementRow{statementRow(true), statementRow(false)}, More: "/bank?page=t", Upload: new(uploadFixture(true)),
		Done: i18n.BankDoneImported, UploadRefusal: &r}
}

// matchInfo is a match: an agent's proposal with everything, or a plain
// one.
func matchInfo(full bool) MatchInfo {
	if !full {
		return MatchInfo{Kind: Label{Raw: "new_kind"}, Status: Label{Key: i18n.MatchStatusMatched}, Reason: "r"}
	}
	rule := Label{Key: i18n.RuleAmount}
	return MatchInfo{Kind: Label{Key: i18n.MatchKindAgent}, Rule: &rule, By: Name{Text: "agent", Agent: true}, Agent: true,
		Proposal: Label{Key: i18n.ProposalMatch}, Status: Label{Key: i18n.MatchStatusOpen}, Reason: "Pay <b>now</b>",
		Targets: []Target{{Candidate: 1, Payment: "p1"}}, Open: true, PostingDay: &day, PostingReason: "Late", Approval: "/approvals/1", Entry: "e / 2026"}
}

// manualMatch is a manual match: refused with every kind of choice, or
// plain.
func manualMatch(failed bool) MatchForm {
	f := MatchForm{LineForm: LineForm{Verb: LineMatch, Line: 1, ID: "line-1-match", Action: "/x"},
		Choices: []Choice{{Value: "payments:p1", Kind: ChoicePayments, Number: 1, Payments: []string{"p1"}}, {Value: "rule:NCHG", Kind: ChoiceRule, Rule: "NCHG"},
			{Value: ChoiceIncoming, Kind: ChoiceIncoming}, {Value: "payments:p2", Kind: ChoiceFound, Payments: []string{"p2"}}, found()},
		Search: "/s"}
	if failed {
		f.Choice, f.ChoiceError, f.TextError, f.Open = "x", i18n.LineChoiceNeeded, i18n.ActionReasonNeeded, true
	}
	return f
}

// found is a payment the line's search found, by its payee.
func found() Choice {
	return Choice{Value: "payments:p3", Kind: ChoiceFound, Payments: []string{"p3"}, Found: &FoundPayment{EndToEnd: "2000-PY1-000001",
		Supplier: "Tyrell", Account: "3000", Amount: Money{Amount: "10.50", Currency: "EUR"}, Entry: "100042"}}
}

// paymentSearch is a line's search: what it found as the match's
// choices, or the found listed without a form, with the next page.
func paymentSearch(form bool) PaymentSearch {
	plain := found()
	plain.Found.Account, plain.Found.Entry = "", ""
	v := PaymentSearch{Back: "/s", Ref: "S1", Line: lineView(false), Filter: PaymentFilter{Action: "/s/lines/1/payments", Currency: "EUR",
		Min: "x", MinError: i18n.SearchAmountInvalid},
		Results: PaymentResults{Found: []Choice{found(), plain}, More: "/s/lines/1/payments?page=t"}}
	if form {
		f := manualMatch(false)
		v.Results.Match = &f
	} else {
		v.Results.Why = i18n.SearchNotOpen
	}
	return v
}

// lineView is a line: open to every decision, or decided.
func lineView(open bool) LineView {
	l := LineView{No: 1, Anchor: "line-1", Amount: Money{Amount: "-10.50", Currency: "EUR"}, BookingDay: day, ValueDay: day, Code: "NCHG",
		BankRef: "B1", OwnerRef: "NONREF", Status: Label{Key: i18n.LineStatusPosted}}
	if !open {
		return l
	}
	outcome := Label{Key: i18n.OutcomeRejected}
	m := matchInfo(true)
	l.Reversal, l.Text, l.LastOutcome, l.Match, l.Status = true, "CHARGES", &outcome, &m, Label{Key: i18n.LineStatusProposed}
	form := func(verb string) *LineForm { return &LineForm{Verb: verb, Line: 1, ID: "line-1-" + verb, Action: "/x"} }
	l.Accept, l.Reject, l.Exclude, l.Post = form(LineAccept), form(LineReject), form(LineExclude), form(LinePost)
	l.Manual = new(manualMatch(false))
	return l
}

// statementPage is a statement: with everything, or plain.
func statementPage(full bool) StatementPage {
	h := StatementHeader{Ref: "S1", Sequence: "1", Format: "mt940", Account: "•••• 3000", OpeningDay: day, ClosingDay: day,
		Opening: Money{Amount: "1.00", Currency: "EUR"}, Closing: Money{Amount: "1.00", Currency: "EUR"}, Lines: 1, Status: Label{Raw: "x"}}
	if !full {
		return StatementPage{Header: h, Report: "/r", Lines: []LineView{lineView(false)}}
	}
	r := refusal()
	h.Bank, h.Previous, h.ReconciledAt, h.ReconciledBy = "MAIN", "/bank/statements/0", &day, &Name{Text: "Avery"}
	return StatementPage{Header: h, Gap: true, Report: "/r", Lines: []LineView{lineView(true)}, Why: i18n.LinesNotYours, Done: i18n.LineDoneMatched,
		DoneLine: 1, Refusal: &r, File: "/s/file", Rules: &LineForm{Verb: "rules", ID: "statement-rules", Action: "/s/rules"}}
}

// figures are a statement's figures: a bank without a ledger balance, or
// with one and nothing unexplained.
func figures(ledger bool) Figures {
	f := Figures{AsOf: day, Closing: Money{Amount: "1.00", Currency: "EUR"}, Excluded: Money{Amount: "0.00", Currency: "EUR"},
		InTransit: Money{Amount: "0.00", Currency: "EUR"}, PostedLater: Money{Amount: "0.00", Currency: "EUR"}}
	if ledger {
		f.Ledger, f.Unexplained = &Money{Amount: "1.00", Currency: "EUR"}, &Money{Amount: "0.00", Currency: "EUR"}
	}
	return f
}

// reconPage is a report: with everything, or a summary alone.
func reconPage(full bool) ReconciliationPage {
	if !full {
		return ReconciliationPage{Bank: HouseBank{Code: "MAIN", Account: "•••• 3000"}, Summary: &ReconSummary{Statements: 1},
			Statements: []ReconStatement{{Path: "/s", Ref: "S1", Anchor: "statement-1", Figures: figures(false)}}}
	}
	rule, kind, outcome := Label{Key: i18n.RuleCode}, Label{Key: i18n.MatchKindRule}, Label{Key: i18n.OutcomeAccepted}
	f := figures(true)
	f.Unexplained = &Money{Amount: "-5.00", Currency: "EUR"}
	return ReconciliationPage{Bank: HouseBank{Code: "MAIN", Account: "•••• 3000"}, Filters: ReconFilters{Path: "/r"},
		Summary: &ReconSummary{Statements: 2, Opening: &Money{Amount: "1.00", Currency: "EUR"}, OpeningDay: &day, Figures: new(figures(true)),
			Counts: []Count{{Status: Label{Key: i18n.LineStatusPosted}, N: 1}}},
		Statements: []ReconStatement{{Path: "/s", Ref: "S1", Sequence: "1", Status: Label{Key: i18n.StatementStatusReconciled}, OpeningDay: day,
			Opening: Money{Amount: "1.00", Currency: "EUR"}, Figures: f, Anchor: "statement-1",
			Lines: []ReconLine{{No: 1, BookingDay: day, Amount: Money{Amount: "1.00", Currency: "EUR"}, Reversal: true, Code: "NCHG",
				Status: Label{Key: i18n.LineStatusPosted}, Match: &kind, Rule: &rule, PostingDay: &day, Outcome: &outcome}}}},
		More: "/r?page=t"}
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

// plain is the markup's text, spaces collapsed.
func plain(t *testing.T, c templ.Component) string {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(markup(t, c)))
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data + " ")
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return strings.Join(strings.Fields(b.String()), " ")
}

// elements are the elements with the tag below n.
func elements(n *html.Node, tag string) []*html.Node {
	var out []*html.Node
	if n.Type == html.ElementNode && n.Data == tag {
		out = append(out, n)
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		out = append(out, elements(c, tag)...)
	}
	return out
}

// fields are a form's fields by name: an input's value, or "" for a
// field the person fills.
func fields(form *html.Node) map[string]string {
	out := map[string]string{}
	for _, tag := range []string{"input", "select", "textarea"} {
		for _, n := range elements(form, tag) {
			name, _ := attr(n, "name")
			value, _ := attr(n, "value")
			if kind, _ := attr(n, "type"); kind == "radio" {
				// A group of radios sends the one checked.
				if _, checked := attr(n, "checked"); !checked {
					value = out[name]
				}
			}
			out[name] = value
		}
	}
	return out
}

// TestBankHelpers: an account is shown by its last four characters
// alone; the list's path drops empty filters; each status has its tone,
// which its word says too; a reason is required where the API needs one;
// zero is zero however it is written.
func TestBankHelpers(t *testing.T) {
	for account, want := range map[string]string{"DE89370400440532013000": "•••• 3000", "3000": "•••• 3000", "12": "•••• 12"} {
		if got := Masked(account); got != want {
			t.Errorf("Masked(%q): got %q, want %q", account, got, want)
		}
	}
	if got := StatementsPath(url.Values{"status": {""}, "house_bank_id": {"b1"}}); got != "/bank?house_bank_id=b1" {
		t.Errorf("StatementsPath: got %q", got)
	}
	if got := StatementsPath(url.Values{"status": {""}}); got != BankPath {
		t.Errorf("StatementsPath, nothing chosen: got %q", got)
	}
	for l, want := range map[Label]string{{Key: i18n.LineStatusPosted}: ds.Success, {Key: i18n.LineStatusExcluded}: ds.Neutral,
		{Key: i18n.LineStatusPending}: ds.Warning, {Key: i18n.LineStatusProposed}: ds.Warning, {Raw: "x"}: ds.Neutral} {
		if got := lineTone(l); got != want {
			t.Errorf("lineTone(%v): got %q, want %q", l, got, want)
		}
	}
	for l, want := range map[Label]string{{Key: i18n.StatementStatusGap}: ds.Warning, {Key: i18n.StatementStatusReconciled}: ds.Success,
		{Key: i18n.StatementStatusImported}: ds.Neutral, {Raw: "x"}: ds.Neutral} {
		if got := statementTag(l).Tone; got != want {
			t.Errorf("statementTag(%v): got tone %q, want %q", l, got, want)
		}
	}
	if !LineRequires(LineExclude) || LineRequires(LineAccept) {
		t.Error("LineRequires: an exclusion needs its reason, an acceptance none")
	}
	for amount, want := range map[string]bool{"0.00": true, "-0.00": true, "0": true, "0.01": false, "-5.00": false, "10": false} {
		if got := Zero(amount); got != want {
			t.Errorf("Zero(%q): got %v, want %v", amount, got, want)
		}
	}
}

// TestBankForms: every form of the bank screens sends what it sent
// before the design system: the upload its CSRF token, idempotency key,
// house bank, format and file as a multipart form; each decision on a
// line the CSRF token, the statement's ETag as If-Match, its own
// idempotency key, the line and its text (and the posting its date, the
// match its choice; the search's match form the same, nothing chosen
// yet); the rules the token, the ETag and the key; the
// filters are GET forms without a token, the search's sent by htmx for
// its results alone.
func TestBankForms(t *testing.T) {
	ctx := locale(t)
	sp := statementPage(true)
	sp.Rules.CSRF, sp.Rules.ETag, sp.Rules.Key = "c", `"3"`, "k"
	sp.Lines = []LineView{refusedLine()}
	sp.Lines[0].Manual.Choice = ChoiceIncoming
	list := statementList(true)
	list.Upload = new(uploadFixture(false))
	forms := map[string]*html.Node{}
	for _, page := range []templ.Component{statementsPage(list), statementDocument(sp), PaymentSearchBody(paymentSearch(true)), reconDocument(reconPage(true))} {
		for _, f := range elements(parse(t, ctx, page), "form") {
			method, _ := attr(f, "method")
			action, _ := attr(f, "action")
			forms[method+" "+action] = f
		}
	}
	for name, want := range map[string]map[string]string{
		"post /bank/statements":   {CSRFField: "c", FieldIdempotency: "k", FieldHouseBank: "", FieldFormat: "", FieldFile: ""},
		"post /s/rules":           {CSRFField: "c", FieldIfMatch: `"3"`, FieldIdempotency: "k"},
		"post /x/match":           {CSRFField: "c", FieldIfMatch: `"3"`, FieldIdempotency: "k", FieldLine: "1", FieldChoice: ChoiceIncoming, FieldComment: ""},
		"post /x":                 {FieldIfMatch: "", FieldIdempotency: "", FieldLine: "1", FieldChoice: "", FieldComment: ""},
		"post /x/post":            {CSRFField: "c", FieldIfMatch: `"3"`, FieldIdempotency: "k", FieldLine: "1", FieldDate: "d", FieldComment: ""},
		"get /bank":               {FieldStatus: "", FieldHouseBank: ""},
		"get /s/lines/1/payments": {FieldAmountMin: "x", FieldAmountMax: "", FieldRunFrom: "", FieldRunTo: ""},
		"get /r":                  {"closing_date_from": "", "closing_date_to": "", "line_status": ""},
	} {
		f := forms[name]
		if f == nil {
			t.Errorf("%s: no such form among %d", name, len(forms))
			continue
		}
		got := fields(f)
		if len(got) != len(want) {
			t.Errorf("%s: got the fields %v, want %v", name, got, want)
		}
		for field, value := range want {
			if v, ok := got[field]; !ok || v != value {
				t.Errorf("%s: field %s: got %q (present %v), want %q", name, field, v, ok, value)
			}
		}
	}
	upload := forms["post /bank/statements"]
	if got, _ := attr(upload, "enctype"); got != "multipart/form-data" {
		t.Errorf("the upload's enctype: got %q, want multipart/form-data", got)
	}
	for _, in := range elements(upload, "input") {
		if name, _ := attr(in, "name"); name == FieldFile {
			if kind, _ := attr(in, "type"); kind != "file" {
				t.Errorf("the upload's file: got type %q, want file", kind)
			}
		}
	}
	search := forms["get /s/lines/1/payments"]
	for key, want := range map[string]string{"hx-get": "/s/lines/1/payments", "hx-target": "#payment-search", "hx-swap": "outerHTML", "hx-push-url": "true"} {
		if got, _ := attr(search, key); got != want {
			t.Errorf("the search's %s: got %q, want %q", key, got, want)
		}
	}
	body := markup(t, PaymentSearchBody(paymentSearch(true)))
	if !strings.HasPrefix(body, `<div class="erp-stack" id="payment-search">`) {
		t.Errorf("the search's answer: got %.80s, want the region htmx replaces", body)
	}
}

// TestBankFolds: a line is the target of the links to it; its decisions
// are folded, and one that holds what the person typed, or an error, is
// open with the error on its field; a reason the API needs is marked
// required; another party's text is never translated and inert for htmx.
func TestBankFolds(t *testing.T) {
	got := markup(t, lineCard(refusedLine()))
	for _, want := range []string{
		`<div class="erp-stack" id="line-1">`,
		`<details><summary>Accept the agent&#39;s proposal</summary>`,
		`<details open><summary>Post the line</summary>`,
		`<details open><summary>Match by hand</summary>`,
		`id="line-1-post-date-error"`, `id="line-1-post-text-error"`, `id="line-1-match-choice-error"`,
		`<textarea class="erp-textarea" rows="3" aria-describedby="line-1-reject-text-help" aria-required="true" id="line-1-reject-text" name="comment">`,
		`<p class="erp-note" hx-disable translate="no">Pay &lt;b&gt;now&lt;/b&gt;</p>`,
		`<p class="erp-note" hx-disable translate="no">CHARGES</p>`,
		`href="/s"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the line: got %s, want %s in it", got, want)
		}
	}
	if decided := markup(t, lineCard(lineView(false))); strings.Contains(decided, "<details") || strings.Contains(decided, "<form") {
		t.Errorf("a decided line: got %s, want no decision", decided)
	}
	only := markup(t, lineCard(LineView{No: 2, Anchor: "line-2", Manual: &MatchForm{LineForm: LineForm{Verb: LineMatch, Line: 2, ID: "l", Action: "/x"}, Search: "/s"}}))
	if !strings.Contains(only, `href="/s"`) || strings.Contains(only, "<form") {
		t.Errorf("a line with nothing to choose: got %s, want the search alone", only)
	}
}

// TestBankTexts: what a match clears, what a line may be matched to and
// a line of the report read as before; an amount keeps its sign (a
// negative one in parentheses) and its currency, the figures as the API
// gave them.
func TestBankTexts(t *testing.T) {
	bare := found()
	bare.Found.Account, bare.Found.Entry, bare.Found.Supplier = "", "", ""
	approval := Label{Key: i18n.MatchKindManual}
	for name, tc := range map[string]struct {
		view templ.Component
		want string
	}{
		"a candidate's payment in a bank file": {targetText(Target{Candidate: 2, Payment: "p1", BankFile: "f1"}, true), "Candidate 2: Payment p1 in bank file f1"},
		"a payment":                            {targetText(Target{Candidate: 1, Payment: "p1"}, false), "Payment p1"},
		"a posting rule":                       {targetText(Target{Rule: "NCHG", RuleText: "Bank charges"}, false), "Posting rule NCHG Bank charges"},
		"a posting rule without a text":        {targetText(Target{Rule: "NCHG"}, false), "Posting rule NCHG"},
		"an incoming payment":                  {targetText(Target{Incoming: true}, false), "An incoming payment, to the bank's incoming payments clearing account"},
		"nothing":                              {targetText(Target{}, false), ""},
		"a candidate's payments":               {choiceText(Choice{Kind: ChoicePayments, Number: 1, Payments: []string{"p1", "p2"}}), "Candidate 1, the payments p1 p2"},
		"a rule to choose":                     {choiceText(Choice{Kind: ChoiceRule, Rule: "NCHG", RuleText: "Bank charges"}), "Posting rule NCHG Bank charges"},
		"a rule to choose without a text":      {choiceText(Choice{Kind: ChoiceRule, Rule: "NCHG"}), "Posting rule NCHG"},
		"the incoming payments to choose":      {choiceText(Choice{Kind: ChoiceIncoming}), "An incoming payment, to the bank's incoming payments clearing account"},
		"a payment found, by its id":           {choiceText(Choice{Kind: ChoiceFound, Payments: []string{"p2"}}), "The payment you found p2"},
		"a payment found":                      {choiceText(found()), "2000-PY1-000001 Tyrell 10.50 EUR paid to the account ending 3000 journal entry 100042"},
		"a payment found, bare":                {foundText(bare), "2000-PY1-000001 – 10.50 EUR"},
		"a debit":                              {money(Money{Amount: "-10.50", Currency: "EUR"}), "(10.50) EUR"},
		"a balance on its day":                 {balanceOn(Money{Amount: "1000.00", Currency: "EUR"}, day), "1,000.00 EUR 2026-10-22"},
		"a report's line":                      {reconLines("/s", reconPage(true).Statements[0].Lines), "1 2026-10-22 NCHG Reverses an earlier booking Posted Matched by a rule Transaction code Agent's last proposal: Accepted 2026-10-22 1.00 EUR"},
		"a report's line waiting": {reconLines("/s", []ReconLine{{No: 2, Amount: Money{Amount: "-1.00", Currency: "EUR"}, Status: Label{Raw: "x"}, Match: &approval, Approval: "/approvals/1"}}),
			"2 – – x Matched by hand Open the approval request (1.00) EUR"},
		"a report's line bare": {reconLines("/s", []ReconLine{{No: 3, Code: "NMSC", Amount: Money{Amount: "1.00", Currency: "EUR"}, Status: Label{Raw: "x"}}}), "3 – NMSC x None None 1.00 EUR"},
		"nothing unexplained":  {ds.LineItems{Totals: figureTotals(figures(true))}, "Unexplained Nothing unexplained"},
		"a difference":         {ds.LineItems{Totals: figureTotals(*reconPage(true).Summary.Figures)}, "Ledger: balance of the bank's account 1.00 EUR"},
		"no ledger account":    {ds.LineItems{Totals: figureTotals(figures(false))}, "None: the house bank has no main bank account"},
		"unexplained":          {reconStatement(reconPage(true).Statements[0]), "Unexplained (5.00) EUR To investigate"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := plain(t, tc.view); !strings.Contains(got, tc.want) || (tc.want == "" && got != "") {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
	if got := markup(t, reconLines("/s", nil)); got != "" {
		t.Errorf("a statement without lines in the report: got %q, want no table", got)
	}
	if got := markup(t, reconLines("/s", reconPage(true).Statements[0].Lines)); !strings.Contains(got, `<a class="erp-link" href="/s#line-1">1</a>`) {
		t.Errorf("a report's line: got %s, want its number linked to the line on its statement's page", got)
	}
}
