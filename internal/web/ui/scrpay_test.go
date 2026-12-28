package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// scrpayComponents are the screens lane scrpay added (received and
// outgoing e-invoices, the deadlines, down payment requests, expense
// reports, an invoice entered without its document, intercompany
// billings to enter, a bank file's report and a statement's gap), with
// the variants their branches need: components() takes them in, so
// TestComponentsRender runs every branch.
func scrpayComponents() map[string]templ.Component {
	out := map[string]templ.Component{}
	for _, part := range []map[string]templ.Component{scrpayPayables(), scrpayEInvoices(), scrpayPayments()} {
		for name, c := range part {
			out[name] = c
		}
	}
	return out
}

// scrpayPayables are the payables screens' variants.
func scrpayPayables() map[string]templ.Component {
	r := refusal()
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	m := Money{"113.00", "CAD"}
	tabs := []StatusTab{{Label: i18n.InvoicesStatusAll, Path: DPRequestsPath, Current: true}}
	companies := []Option{{Value: "1", Text: "3000 Maple"}}
	dpDoc := DPRequestDoc{Number: "DP1", Company: "3000 Maple", Supplier: PartyName{Number: "BP1", Name: "Acme"}, SupplierPath: "/suppliers/1",
		Order: "PO1", OrderPath: "/purchase-orders/1", TaxCode: "P1", Due: day, Created: day, Amount: m, Tax: Money{"13.00", "CAD"},
		Status: Label{Key: i18n.DPReqStatusOpen, Raw: "open"}, Done: i18n.DPReqDoneCreated, Refusal: &r,
		Cancel: &ReasonForm{Action: "/down-payment-requests/1/cancel", CSRF: "c", ETag: `"1"`, Key: "k", ReasonError: i18n.ActionReasonNeeded}}
	cancelled := dpDoc
	cancelled.Cancel, cancelled.Refusal, cancelled.Done, cancelled.CancelReason, cancelled.Order, cancelled.SupplierPath = nil, nil, "", "Twice", "", ""
	dpForm := DPRequestForm{CSRF: "c", Key: "k", Companies: companies, Suppliers: []Option{{Value: "BP1", Text: "BP1 Acme"}},
		Values: map[string]string{FieldDPAmount: "x"}, Errors: map[string]FormSaid{FieldDPAmount: {Key: i18n.ScrAmountInvalid}}, Refusal: &r}
	posted := day
	exp := ExpenseDoc{Number: "ER1", Company: "3000 Maple", Employee: PartyName{Number: "BP9", Name: "Sam"}, EmployeePath: "/suppliers/9",
		Status: Label{Key: i18n.ExpStatusEntered, Raw: "entered"}, Date: day, Gross: m, Tax: Money{"13.00", "CAD"}, Net: Money{"100.00", "CAD"},
		Lines: []ExpenseLineView{{No: 1, Date: day, Type: "MEALS", TypeName: "Meals", Account: "6420 Meals", TaxCode: "P1", Center: "SALES Sales",
			Amount: m, Tax: Money{"13.00", "CAD"}, Net: Money{"100.00", "CAD"}}, {No: 2, Date: day, Type: "OLD", Account: "6400 Travel", Amount: m,
			Tax: Money{"0.00", "CAD"}, Net: m}},
		Done: i18n.ExpDoneCreated, Refusal: &r, Post: &ExpensePostForm{Action: "/expense-reports/1/post", CSRF: "c", ETag: `"1"`, Key: "k", Date: "x",
			DateError: i18n.ActionDateInvalid}}
	postedExp := exp
	postedExp.Post, postedExp.Refusal, postedExp.Done, postedExp.Posted, postedExp.NetDue = nil, nil, "", &posted, &posted
	postedExp.Entry, postedExp.EntryPath, postedExp.Term = "1400000001", "/journal/entries/1", "NT30"
	expForm := ExpenseForm{CSRF: "c", Key: "k", Companies: companies, Values: map[string]string{FieldExpEmployee: ""},
		Employee: Lookup{Kind: LookupEmployee, Listed: true}, Centers: Lookup{Kind: LookupCostCenter, Listed: true},
		Currency: Lookup{Kind: LookupCurrency, Listed: true, Entries: []ds.Entry{{Code: "CAD", Name: "Canadian Dollar"}, {Code: "EUR", Name: "Euro"}}},
		Types:    Lookup{Kind: LookupExpenseType, Listed: true, Entries: []ds.Entry{{Code: "TRAVEL", Name: "Travel"}, {Code: "MEALS", Name: "Meals"}}},
		TaxCodes: Lookup{Kind: LookupInputTaxCode, Listed: true, Entries: []ds.Entry{{Code: "P1", Name: "Input tax"}}},
		Errors:   map[string]FormSaid{FieldExpEmployee: {Key: i18n.ExpEmployeeNeeded}}, CanAdd: true, LinesError: i18n.ExpLinesNeeded, Refusal: &r,
		Lines: []ExpenseLine{{No: 1, Values: map[string]string{FieldExpLineAmount: "x"}, Errors: map[string]i18n.Key{FieldExpLineAmount: i18n.ScrAmountInvalid},
			Refused: []string{"The expense type is unknown."}}, {No: 2}}}
	newInv := NewInvoiceForm{NewInvoiceLists: newInvoiceLists(), CSRF: "c", Key: "k", Companies: companies, Values: map[string]string{FieldNewInvKind: "invoice"},
		Errors: map[string]FormSaid{FieldNewInvReference: {Key: i18n.NewInvReferenceNeeded}, FieldNewInvAccount: {Key: i18n.NewInvAccountNeeded}}, Refusal: &r}
	bill := ICBillingRow{Number: "BD1", Supplying: "AE01", Receiving: "3000", Order: "PO42", Date: day, Net: m, Tax: m, Gross: m,
		Enter: &ICBillingEnterForm{ID: "icbilling-1", Action: "/intercompany-billings/1/enter", CSRF: "c", Key: "k"}}
	return map[string]templ.Component{
		"DPRequests":            DPRequests(signedIn(), DPRequestList{Tabs: tabs, Companies: companies, New: NewDPRequestPath, More: "/x?page=2", Rows: []DPRequestRow{{Path: "/down-payment-requests/1", Number: "DP1", Status: Label{Key: i18n.DPReqStatusOpen, Raw: "open"}, Company: "3000 Maple", Supplier: PartyName{Number: "BP1", Name: "Acme"}, Due: day, Amount: m, Tax: m}}}),
		"DPRequests invalid":    DPRequests(signedIn(), DPRequestList{Invalid: true}),
		"DPRequests refused":    DPRequests(signedIn(), DPRequestList{Refusal: &r}),
		"DPRequest":             DPRequest(signedIn(), dpDoc),
		"DPRequest cancelled":   DPRequest(signedIn(), cancelled),
		"NewDPRequest":          NewDPRequest(signedIn(), dpForm),
		"NewDPRequest barred":   NewDPRequest(signedIn(), DPRequestForm{Barred: true}),
		"NewDPRequest fresh":    NewDPRequest(signedIn(), DPRequestForm{CSRF: "c", Key: "k"}),
		"Expenses":              Expenses(signedIn(), ExpenseList{Tabs: tabs, Companies: companies, New: NewExpensePath, Rows: []ExpenseRow{{Path: "/expense-reports/1", Number: "ER1", Status: Label{Key: i18n.ExpStatusPosted, Raw: "posted"}, Date: day, Company: "3000 Maple", Employee: PartyName{Number: "BP9", Name: "Sam"}, Gross: m, Tax: m}}}),
		"Expense":               Expense(signedIn(), exp),
		"Expense posted":        Expense(signedIn(), postedExp),
		"NewExpense":            NewExpense(signedIn(), expForm),
		"NewExpense barred":     NewExpense(signedIn(), ExpenseForm{Barred: true}),
		"NewExpense fresh":      NewExpense(signedIn(), ExpenseForm{CSRF: "c", Key: "k", Lines: []ExpenseLine{{No: 1}}}),
		"NewInvoice":            NewInvoice(signedIn(), newInv),
		"NewInvoice barred":     NewInvoice(signedIn(), NewInvoiceForm{Barred: true}),
		"NewInvoice fresh":      NewInvoice(signedIn(), NewInvoiceForm{CSRF: "c", Key: "k"}),
		"ICBillings":            ICBillings(signedIn(), ICBillingList{FromInvoices: true, Companies: companies, Rows: []ICBillingRow{bill, {Number: "BD2", Date: day, Net: m, Tax: m, Gross: m}}, More: "/x?page=2"}),
		"ICBillings refused":    ICBillings(signedIn(), ICBillingList{Refusal: &r}),
		"ICBillings entry":      ICBillings(signedIn(), ICBillingList{Refusal: &r, Shown: true, Rows: []ICBillingRow{bill}}),
		"ICBillings invalid":    ICBillings(signedIn(), ICBillingList{Invalid: true}),
		"InvoiceList ways":      Invoices(signedIn(), InvoiceList{Capture: true, Ways: []Way{{Path: NewInvoicePath, Label: i18n.NewInvLink}}}),
		"InvoiceList ways only": Invoices(signedIn(), InvoiceList{Ways: []Way{{Path: DPRequestsPath, Label: i18n.DPReqLink}}}),
	}
}

// scrpayEInvoices are the e-invoices area's variants.
func scrpayEInvoices() map[string]templ.Component {
	r := refusal()
	day := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	m := Money{"1050.00", "AED"}
	area := EInvoiceArea{Outgoing: OutgoingEInvoicesPath, Deadlines: EInvoiceDeadlinesPath}
	held := EInvoiceDoc{Area: area, Title: "INV-7", Company: "AE01 Gulf", Connector: "Evatra", Message: "MSG-1", Receiver: "0235:1", SHA256: "ab",
		Changed: "cd", ChangedAt: &day, Specification: "PINT AE", Number: "INV-7", Kind: "380", Supplier: "Desert Co", SupplierPath: "/suppliers/1",
		Problem: "No order", ProblemCode: Label{Raw: "payables.capture_needs_order"}, Status: Label{Key: i18n.EInvStatusHeld, Raw: "held"}, Size: 2048,
		Received: day, Acknowledged: &day, Processed: &day, Issued: &day, Gross: &m, Download: "/e-invoices/1/content", Done: i18n.EInvDoneHeld, Refusal: &r,
		Retry:   &EInvoiceRetryForm{Action: "/e-invoices/1/retry", CSRF: "c", ETag: `"1"`, Key: "k"},
		Link:    &EInvoiceLinkForm{Action: "/e-invoices/1/link", CSRF: "c", ETag: `"1"`, Key: "k", Invoice: "x", Company: "1", InvoiceError: i18n.EInvLinkUnknown},
		Dismiss: &ReasonForm{Action: "/e-invoices/1/dismiss", CSRF: "c", ETag: `"1"`, Key: "k", ReasonError: i18n.ActionReasonNeeded}}
	entered := EInvoiceDoc{Title: "MSG-2", Message: "MSG-2", Status: Label{Key: i18n.EInvStatusEntered, Raw: "entered"}, Received: day, Entered: &day,
		Invoice: "5100000001", InvoicePath: "/invoices/1", Reference: "INV-8", Resolution: "linked", Resolved: &day, Dismissal: "Twice", Supplier: "Desert Co"}
	tr := &OutgoingTransmission{Connector: "Evatra", BusinessType: "B2B", Tracking: "T1", Problem: "x: y", Status: Label{Raw: "completed"},
		Delivery: Label{Raw: "accepted"}, TaxData: Label{Raw: "TDD_FAILED"}, Awaited: "TDD_SEND", Attempts: 1, Submitted: &day, Completed: &day}
	out := OutgoingDoc{Document: "CI1", DocumentPath: "/customer-invoices/1", Company: "AE01 Gulf", TypeCode: "380", Kind: "invoice",
		Specification: "PINT AE", Transaction: "00000000", Customer: PartyName{Number: "BP2", Name: "Buyer"}, Status: Label{Key: i18n.EInvOutStatusValid, Raw: "valid"},
		Issued: day, Rendered: day, Net: m, Tax: m, Gross: m, Problems: []string{"BR-1: missing"}, Transmission: tr, Done: i18n.EInvDoneTaxRetry,
		Job: "/operations/1", Refusal: &r, Retry: &EInvoiceRetryForm{Action: "/outgoing-e-invoices/1/retry-tax-data", CSRF: "c", ETag: `"1"`, Key: "k"},
		Withdraw: &EInvoiceRetryForm{Action: "/outgoing-e-invoices/1/withdraw-tax-data", CSRF: "c", ETag: `"1"`, Key: "k"}}
	rows := []DeadlineRow{{Document: "CI1", DocumentPath: "/customer-invoices/1", Kind: "invoice", Customer: PartyName{Number: "BP2", Name: "Buyer"},
		Issued: day, Deadline: day, Overdue: true, DaysLeft: -2, Gross: m, EInvoicePath: "/outgoing-e-invoices/1", EInvoiceStatus: Label{Raw: "invalid"},
		Transmission: Label{Raw: "failed"}}, {Document: "CI2", Kind: "credit_memo", Issued: day, Deadline: day, DaysLeft: 3, Gross: m}}
	tabs := []StatusTab{{Label: i18n.InvoicesStatusAll, Path: EInvoicesPath, Current: true}}
	return map[string]templ.Component{
		"EInvoices": EInvoices(signedIn(), EInvoiceList{Area: area, Tabs: tabs, Companies: []Option{{Value: "1", Text: "AE01"}}, More: "/x?page=2",
			Done: i18n.EInvDoneFetching, DoneJob: "/operations/1", Fetch: &EInvoiceFetchForm{CSRF: "c", Key: "k", Connectors: []Option{{Value: "1", Text: "Evatra"}},
				Error: i18n.EInvFetchConnectorNeeded, Refusal: &r},
			Rows: []EInvoiceRow{{Path: "/e-invoices/1", Number: "INV-7", Company: "AE01 Gulf", Connector: "Evatra", Status: Label{Key: i18n.EInvStatusHeld, Raw: "held"},
				Received: day, Issued: &day, Gross: &m, Supplier: "Desert Co", Problem: Label{Raw: "payables.capture_needs_order"}}, {Path: "/e-invoices/2", Received: day}}}),
		"EInvoices why":     EInvoices(signedIn(), EInvoiceList{Fetch: &EInvoiceFetchForm{Why: i18n.EInvFetchNoConnector}, Invalid: true}),
		"EInvoices refused": EInvoices(signedIn(), EInvoiceList{Refusal: &r, Fetch: &EInvoiceFetchForm{CSRF: "c", Key: "k"}}),
		"EInvoice held":     EInvoice(signedIn(), held),
		"EInvoice entered":  EInvoice(signedIn(), entered),
		"EInvoice bare":     EInvoice(signedIn(), EInvoiceDoc{Title: "MSG-3", Message: "MSG-3", Status: Label{Raw: "received"}, Received: day}),
		"OutgoingEInvoices": OutgoingEInvoices(signedIn(), OutgoingList{Area: area, Received: EInvoicesPath, Tabs: tabs, More: "/x?page=2",
			Rows: []OutgoingRow{{Path: "/outgoing-e-invoices/1", Document: "CI1", Company: "AE01", TypeCode: "380", Customer: PartyName{Number: "BP2"}, Issued: day,
				Status: Label{Key: i18n.EInvOutStatusInvalid, Raw: "invalid"}, Transmission: Label{Raw: "failed"}, TaxData: Label{Key: i18n.EInvOutTaxFailed}, Gross: m}}}),
		"OutgoingEInvoices invalid": OutgoingEInvoices(signedIn(), OutgoingList{Invalid: true}),
		"OutgoingEInvoices refused": OutgoingEInvoices(signedIn(), OutgoingList{Refusal: &r}),
		"OutgoingEInvoice":          OutgoingEInvoice(signedIn(), out),
		"OutgoingEInvoice unsent":   OutgoingEInvoice(signedIn(), OutgoingDoc{Document: "CI2", Status: Label{Raw: "valid"}, Issued: day, Rendered: day, Gross: m}),
		"EInvoiceDeadlines": EInvoiceDeadlines(signedIn(), DeadlineList{Area: area, Received: EInvoicesPath, KeyDate: "2026-12-01", Count: 2, Overdue: 1,
			Rows: rows, More: "/x?page=2", DateError: i18n.ActionDateInvalid}),
		"EInvoiceDeadlines choose":  EInvoiceDeadlines(signedIn(), DeadlineList{CompanyNeeded: true}),
		"EInvoiceDeadlines invalid": EInvoiceDeadlines(signedIn(), DeadlineList{Invalid: true}),
		"EInvoiceDeadlines refused": EInvoiceDeadlines(signedIn(), DeadlineList{Refusal: &r}),
	}
}

// scrpayPayments are a bank file's download and report and a statement's
// gap, accepted or to accept.
func scrpayPayments() map[string]templ.Component {
	r := refusal()
	f := fileView(false)
	f.Download = BankFilePath("1", "f1") + "/" + BankFileContent
	f.Report = &BankFileReportForm{ID: "report-f1", Action: BankFilePath("1", "f1") + "/" + BankFileReport, CSRF: "c", ETag: `"1"`, Key: "k",
		Outcome: FileOutcomeReject, Reference: "x", OutcomeError: i18n.FileReportOutcomeNeeded, ReasonError: i18n.FileReportReasonNeeded,
		ReferenceError: i18n.FileReportRefTooLong, Format: "pain.001.001.03", Method: "T"}
	accepted := statementPage(true)
	accepted.GapAccepted = &GapAcceptance{By: Name{Text: "Alex"}, At: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Reason: "Bank holiday"}
	gap := statementPage(true)
	gap.AcceptGap = &GapForm{Action: "/bank/statements/1/accept-gap", CSRF: "c", ETag: `"1"`, Key: "k", ReasonError: i18n.ActionReasonNeeded}
	return map[string]templ.Component{
		"FilesSection report": FilesSection(FilesView{Run: "/payments/1", Files: []BankFileView{f}, Refusal: &r}),
		"Statement gap":       Statement(signedIn(), gap),
		"Statement accepted":  Statement(signedIn(), accepted),
	}
}

// TestScrpayViews: each screen says what it is for and carries its
// forms' actions, version and key; figures are the API's, with their
// currency.
func TestScrpayViews(t *testing.T) {
	ctx := locale(t)
	c := scrpayComponents()
	for name, want := range map[string][]string{
		"DPRequests":              {"Down payment requests", `href="/down-payment-requests/new"`, "BP1", "113.00", "CAD"},
		"DPRequest":               {`action="/down-payment-requests/1/cancel"`, `name="if_match"`, "Cancel the request", `href="/purchase-orders/1"`},
		"DPRequest cancelled":     {"Twice", "Reason for the cancellation"},
		"NewDPRequest":            {`action="/down-payment-requests/new"`, "Enter the amount as digits", `list="dprequest-suppliers"`},
		"Expense":                 {"MEALS Meals", "SALES Sales", `action="/expense-reports/1/post"`, "Post the report", "Net amount"},
		"Expense posted":          {`href="/journal/entries/1"`, "NT30", "Posted on"},
		"NewExpense":              {`name="exp_amount"`, "The expense type is unknown.", "Enter at least one expense.", `value="add"`},
		"NewInvoice":              {`action="/invoices/new"`, "invoice number.", "Credit memo"},
		"ICBillings":              {`action="/intercompany-billings/1/enter"`, "Enter as supplier invoice", "BD2"},
		"InvoiceList ways":        {`href="/invoices/new"`, "Enter without a document"},
		"EInvoices":               {`action="/e-invoices/fetch"`, "Fetch now", `href="/operations/1"`, `href="/outgoing-e-invoices"`, "payables.capture_needs_order"},
		"EInvoice held":           {`href="/e-invoices/1/content"`, `action="/e-invoices/1/retry"`, `action="/e-invoices/1/link"`, `action="/e-invoices/1/dismiss"`, "No order"},
		"EInvoice entered":        {`href="/invoices/1"`, "linked", "Twice"},
		"EInvoice bare":           {"MSG-3"},
		"OutgoingEInvoice":        {`action="/outgoing-e-invoices/1/retry-tax-data"`, `action="/outgoing-e-invoices/1/withdraw-tax-data"`, "BR-1: missing", "TDD_FAILED"},
		"OutgoingEInvoice unsent": {"Not sent yet"},
		"EInvoiceDeadlines":       {"Overdue", "-2", `href="/outgoing-e-invoices/1"`, "Not rendered"},
		"FilesSection report":     {`href="/payments/1/files/f1/content"`, `action="/payments/1/files/f1/report"`},
		"Statement gap":           {`action="/bank/statements/1/accept-gap"`},
		"Statement accepted":      {"Bank holiday", "Alex"},
	} {
		var b strings.Builder
		if err := c[name].Render(ctx, &b); err != nil {
			t.Fatal(err)
		}
		for _, w := range want {
			if !strings.Contains(b.String(), w) {
				t.Errorf("%s: no %q", name, w)
			}
		}
	}
}
