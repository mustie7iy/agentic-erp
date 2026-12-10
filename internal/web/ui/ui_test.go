package ui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/a-h/templ"
	templruntime "github.com/a-h/templ/runtime"
	"golang.org/x/net/html"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

var errWrite = errors.New("write refused")

// failAfter accepts n writes, then refuses every one.
type failAfter struct{ n int }

func (f *failAfter) Write(p []byte) (int, error) {
	if f.n == 0 {
		return 0, errWrite
	}
	f.n--
	return len(p), nil
}

func shell() Shell {
	return Shell{Title: i18n.HomeTitle, Current: "/", CSS: "/static/css/workspace.0.css", Script: "/static/vendor/htmx.0.js",
		Design: Design{Tokens: "/static/css/tokens.0.css", CSS: "/static/css/erpds.0.css", Script: "/static/js/erpds.0.js"}}
}

// components are every component, rendered alone.
func components() map[string]templ.Component {
	out := map[string]templ.Component{
		"Layout":          Layout(shell(), Value("content")),
		"Notice":          Notice("n", i18n.HomeNotice, Value("message")),
		"SummaryList":     SummaryList([]Row{{Key: i18n.StatusState, Value: Value("v")}}),
		"Tag":             Tag(i18n.TagPlanned, ""),
		"ButtonLink":      ButtonLink("/", i18n.NotFoundHome),
		"Code":            Code("v1.0.0"),
		"Paragraph":       Paragraph(i18n.HomeJobsCount, 2),
		"Home":            Home(signedIn(), HomePage{Companies: []string{"Acme GmbH"}}),
		"home alone":      homePage(Shell{}, HomePage{}),
		"Screen":          Screen(continuing(), Value("page")),
		"SignIn":          SignIn(shell(), SignInForm{Code: "acme", Return: "/"}),
		"signInContent":   signInContent(SignInForm{Code: "Acme", Error: i18n.SignInInvalid}),
		"Problem":         Problem(shell(), i18n.SignInFailedTitle, i18n.SignInFailedBody, "/login", i18n.SignInAgain),
		"problemContent":  problemContent(i18n.RefusedTitle, i18n.RefusedBody, "/", i18n.NotFoundHome),
		"Continue":        Continue(continuing()),
		"continueContent": continueContent("/"),
		"StatusPage":      StatusPage(shell(), Status{Version: "v1.2.3", Revision: "abc"}),
		"statusContent":   statusContent(Status{Version: "devel"}),
		"NotFound":        NotFound(shell()),
		"notFoundContent": notFoundContent(),
		"Inbox":           Inbox(signedIn(), inboxFull()),
		"inbox empty":     inboxContent(InboxPage{}),
		"inbox refused":   inboxContent(InboxPage{Refusal: &Refusal{Title: i18n.InboxRefusedTitle, Message: i18n.ProblemPermission, Code: "identity.permission_missing"}}),
		"inbox last page": inboxContent(InboxPage{Approvals: []Approval{approval(false)}}),
		"Card":            Card(approval(true)),
		"card plain":      Card(Approval{Path: "/approvals/2", Title: "t", Kind: Label{Raw: "new_kind"}}),
		"Fact":            Fact(i18n.ApprovalKind, Value("v")),
		"Amount":          Amount(Money{Amount: "1.00", Currency: "EUR"}),
		"Principal":       Principal(Name{Text: "Avery"}),
		"principal agent": Principal(Name{Text: "Matcher", Agent: true}),
		"principal none":  Principal(Name{}),
		"Date":            Date(day),
		"StatusTag":       StatusTag(Label{Key: i18n.StatusApproved}),
		"status raw":      StatusTag(Label{Raw: "on_hold"}),
		"Barred":          Barred(i18n.InboxBarredBody, []string{"a.b", "c.d"}),
		"RefusalNotice":   RefusalNotice(refusal()),
		"refusal other":   RefusalNotice(Refusal{Title: i18n.RefusalTitle, Fallback: "Gone", Code: "x.y"}),
		"Request":         Request(signedIn(), requestPage(true)),
		"request own":     requestContent(ownRequest()),
		"ApprovalTabs":    ApprovalTabs([]StatusTab{{Label: i18n.TabDecide, Path: "/approvals", Current: true}, {Label: i18n.TabMine, Path: "/approvals?view=mine"}}),
		"ApprovalFilterForm": ApprovalFilterForm(ApprovalFilters{View: ViewAll, Clear: "/approvals?view=all",
			Statuses: []LabelOption{{Value: "pending", Label: Label{Key: i18n.StatusPending}, Selected: true}},
			Kinds:    []LabelOption{{Value: "new_kind", Label: Label{Raw: "new_kind"}}}}),
		"inbox filters": ApprovalFilterForm(ApprovalFilters{Clear: "/approvals"}),
		"labelSelect":   labelSelect("s", "status", i18n.ApprovalsFilterStatus, i18n.ApprovalsFilterAnyStatus, []LabelOption{{Value: "a", Label: Label{Raw: "a"}}}),
		"ObjectSection": ObjectSection(RequestPage{Approval: approval(false), Object: &ObjectSummary{Rows: []Row{{Key: i18n.SummaryNumber, Value: Value("1")}},
			Link: "/invoices/1", LinkText: i18n.ObjectOpenInvoice}}),
		"object no link": ObjectSection(RequestPage{Approval: approval(false), Object: &ObjectSummary{}}),
		"object refused": ObjectSection(RequestPage{Approval: approval(false), ObjectRefusal: new(refusal())}),
		"object note":    ObjectSection(RequestPage{Approval: approval(false), ObjectNote: i18n.ObjectHidden}),
		"WithdrawForm":   WithdrawForm(DecideForms{Action: "/approvals/1", CSRF: "c", ETag: `"1"`, WithdrawKey: "k3", Withdrawal: "x", WithdrawError: i18n.WithdrawReasonNeeded}),
		"inbox mine":     inboxContent(InboxPage{View: ViewMine, Approvals: []Approval{approval(false)}}),
		"inbox all":      inboxContent(InboxPage{View: ViewAll}),
		"inboxList":      inboxList(inboxFull()),
		"request unsent": requestContent(RequestPage{Approval: approval(false), Why: i18n.DecideClosed, Unsent: "x"}),
		"unsentText":     unsentText("x"),
		"request closed": requestContent(requestPage(false)),
		"StepItem":       StepItem(Step{No: 1, Required: 2, Approvals: 1, Current: true}),
		"step done":      StepItem(Step{No: 1, Required: 1, Approvals: 1}),
		"DecisionItem":   DecisionItem(Decision{Label: Label{Key: i18n.StatusRejected}, By: Name{Text: "B"}, At: day, Comment: "No"}),
		"decision bare":  DecisionItem(Decision{Label: Label{Key: i18n.StatusApproved}, By: Name{Text: "B"}, At: day}),
		"DecideForm":     DecideForm(forms(), true),
		"decide reject":  DecideForm(forms(), false),
		"decideHidden":   decideHidden("c", `"1"`, "k"),
		"CommentField":   CommentField("f", i18n.DecideComment, i18n.DecideCommentHint, "text", i18n.DecideTooLong),
		"comment plain":  CommentField("f", i18n.DecideComment, i18n.DecideCommentHint, "", ""),
		// The supplier invoices (T73e).
		"Invoices":           Invoices(signedIn(), invoiceList()),
		"queue invalid":      invoicesContent(InvoiceList{Invalid: true}),
		"queue refused":      invoicesContent(InvoiceList{Refusal: &Refusal{Title: i18n.InvoicesRefusedTitle, Code: "x.y", Fallback: "No"}}),
		"queue empty":        invoicesContent(InvoiceList{Filters: InvoiceFilters{From: "x", FromError: i18n.FilterDateInvalid}}),
		"queue last page":    invoicesContent(InvoiceList{Rows: []InvoiceRow{invoiceRow(false)}}),
		"StatusTabs":         StatusTabs([]StatusTab{{Label: i18n.InvoicesStatusAll, Path: "/invoices", Current: true}, {Label: i18n.InvoiceStatusParked, Path: "/invoices?status=parked"}}),
		"FilterForm":         FilterForm(InvoiceFilters{Supplier: Supplier{ID: "s1", Name: "Northwind", Number: "BP1"}, SupplierClear: "/invoices"}, []Option{{Value: "c1", Text: "Acme", Selected: true}}),
		"filters plain":      FilterForm(InvoiceFilters{}, nil),
		"InputField":         InputField("i", "n", "date", i18n.FilterFrom, i18n.FilterDateHint, "x", i18n.FilterDateInvalid),
		"input plain":        InputField("i", "n", "text", i18n.FilterNumber, i18n.FilterNumberHint, "", ""),
		"InvoiceCard":        InvoiceCard(invoiceRow(true)),
		"card plain invoice": InvoiceCard(InvoiceRow{Path: "/invoices/2", Number: "SI2", Kind: Label{Raw: "invoice"}, Status: Label{Raw: "new"}}),
		"supplierFilter":     supplierFilter(invoiceRow(false)),
		"SupplierName":       SupplierName(Supplier{ID: "s1"}),
		"Data":               Data("INV-1"),
		"Day":                Day(day),
		"Number":             Number(10),
		"Quantity":           Quantity("12.5", "KG"),
		"InvoiceStatusTag":   InvoiceStatusTag(Label{Key: i18n.InvoiceStatusOnHold}),
		"Invoice":            Invoice(signedIn(), invoicePage(true)),
		"invoice plain":      invoiceContent(invoicePage(false)),
		"DocumentPanel":      DocumentPanel("/invoices/1/document"),
		"document none":      DocumentPanel(""),
		"LinesTable":         LinesTable(invoicePage(true).Lines),
		"HeaderCell":         HeaderCell(i18n.LineNo),
		"LineRow":            LineRow(Line{No: 1, OrderItem: 10, Quantity: "1", Unit: "EA", Amount: Money{Amount: "1.00", Currency: "EUR"}, TaxCode: "V1"}),
		"line bare":          LineRow(Line{No: 2, Quantity: "1", Unit: "EA", Amount: Money{Amount: "1.00", Currency: "EUR"}}),
		"MatchSection":       MatchSection(invoicePage(true)),
		"match no order":     MatchSection(InvoicePage{}),
		"match refused":      MatchSection(InvoicePage{HasOrder: true, MatchError: &Refusal{ID: "m", Title: i18n.MatchTitle, Code: "x.y"}}),
		"match none":         MatchSection(InvoicePage{HasOrder: true}),
		"MatchResult":        MatchResult(MatchView{When: day, By: Name{Text: "A"}, Config: 1, Clean: true}),
		"match issues":       MatchResult(*invoicePage(true).Match),
		"IssueItem":          IssueItem(Issue{Label: Label{Key: i18n.MatchIssuePrice}, Line: 1, Message: "m"}),
		"issue bare":         IssueItem(Issue{Label: Label{Raw: "new_issue"}, Message: "m"}),
		"OrderLink":          OrderLink("/invoices/1/order"),
		"OrderPage":          OrderPage(signedIn(), orderView(false)),
		"orderPageContent":   orderPageContent(orderView(true)),
		"OrderSection":       OrderSection(orderView(false)),
		"orderBody":          orderBody(OrderView{Header: OrderHeader{Number: "PO1"}}),
		"OrderItemsTable":    OrderItemsTable(orderView(false).Items),
		"OrderItemRow":       OrderItemRow(OrderItemView{No: 1, Ordered: "1", Received: "0", Unit: "EA", Price: Money{Amount: "1.00", Currency: "EUR"}, TaxCode: "V1"}),
		"order item bare":    OrderItemRow(OrderItemView{No: 2, Ordered: "1", Received: "0", Unit: "EA", Price: Money{Amount: "1.00", Currency: "EUR"}}),
		"ReceiptsTable":      ReceiptsTable(orderView(false).Receipts),
		"ReceiptRow":         ReceiptRow(ReceiptView{Number: "GR1", Date: day, OrderItem: 1, Quantity: "1", Unit: "EA"}),
		"RecsSection":        RecsSection(invoicePage(true)),
		"recs refused":       RecsSection(InvoicePage{RecsError: &Refusal{ID: "r", Title: i18n.RecsRefusedTitle, Code: "x.y"}}),
		"recs none":          RecsSection(InvoicePage{}),
		"recs not yours":     RecsSection(InvoicePage{Recs: []RecommendationView{recommendation(false)}, RecsWhy: i18n.RecNotYours}),
		"RecItem":            RecItem(recommendation(true)),
		"rec decided":        RecItem(recommendation(false)),
		"OutcomeTag":         OutcomeTag(Label{Key: i18n.RecAccepted}),
		"RecForm":            RecForm(RecommendationForm{Action: "/x", ID: "r", Outcome: "", OutcomeError: i18n.RecOutcomeNeeded, CommentError: i18n.DecideTooLong}),
		"rec form plain":     RecForm(RecommendationForm{Action: "/x", ID: "r", Outcome: "accepted"}),
		"OutcomeChoice":      OutcomeChoice(RecommendationForm{ID: "r", Outcome: "ignored"}, "ignored"),
		"ActionsSection":     ActionsSection(invoicePage(true)),
		"actions none":       ActionsSection(InvoicePage{Why: i18n.ActionsNone}),
		"ActionFormView":     ActionFormView(ActionForm{Verb: ActReverse, Action: "/x", Text: "t", Date: "d", TextError: i18n.ActionReasonNeeded, DateError: i18n.ActionDateInvalid}),
		"action match":       ActionFormView(ActionForm{Verb: ActMatch, Action: "/x"}),
		"RefusalPage":        RefusalPage(shell(), i18n.DocumentTitle, "/invoices/1", i18n.OrderBack, refusal()),
		"refusalPageContent": refusalPageContent(i18n.DocumentTitle, "/invoices/1", i18n.OrderBack, refusal()),
		// A parked invoice's change and a refused tax's figures (T73e2).
		"actions with change": ActionsSection(InvoicePage{Edit: "/invoices/1/edit", Why: i18n.ActionsNone}),
		"tax refused":         RefusalNotice(Refusal{Title: i18n.InvoiceRefusedTitle, Code: "payables.tax_mismatch", Tax: taxFigures()}),
		"TaxFiguresView":      TaxFiguresView("r", *taxFigures()),
		"InvoiceEdit":         InvoiceEdit(signedIn(), invoiceForm(true)),
		"invoiceEditContent":  invoiceEditContent(invoiceForm(false)),
		"AmountField":         AmountField("a", FieldGross, i18n.InvoiceGross, "EUR", "x", i18n.EntryAmountInvalid),
		"amount plain":        AmountField("a", FieldGross, i18n.InvoiceGross, "EUR", "1.00", ""),
		"ItemInputView":       ItemInputView("/invoices/1/edit", invoiceForm(true).Items[0], true),
		"item plain":          ItemInputView("/invoices/1/edit", invoiceForm(false).Items[0], false),
		// Lines added and left out, tax per code and an outdated match's
		// issues (T73e3).
		"InvoiceItemsSwap": InvoiceItemsSwap(invoiceForm(true)),
		// Rendered on their own too, so their error paths run (batch 38).
		"InvoiceItems":     InvoiceItems(invoiceForm(true)),
		"itemFieldView":    itemFieldView(invoiceForm(true).Items[0], FieldItemAccount, true),
		"lines full":       invoiceButtons(InvoiceForm{Items: make([]ItemInput, MaxFormLines)}),
		"invoice with tax": invoiceContent(InvoicePage{Tax: taxFigures(), Why: i18n.ActionsNone}),
		"match outdated":   RefusalNotice(Refusal{Title: i18n.InvoiceRefusedTitle, Code: "payables.match_outdated", Issues: []Issue{{Label: Label{Key: i18n.MatchIssueQuantity}, Line: 1, Message: "m"}}}),
	}
	for name, c := range bankComponents() {
		out[name] = c
	}
	for name, c := range paymentComponents() {
		out[name] = c
	}
	for name, c := range closeComponents() {
		out[name] = c
	}
	for name, c := range journalComponents() {
		out[name] = c
	}
	for name, c := range reportComponents() {
		out[name] = c
	}
	for name, c := range captureComponents() {
		out[name] = c
	}
	for name, c := range downPaymentComponents() {
		out[name] = c
	}
	return out
}

// paymentComponents are the payment run screens (T73f) and their parts,
// with the variants their branches need.
func paymentComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"Runs":               Runs(signedIn(), runList(true)),
		"runs plain":         runsPage(runList(false)),
		"runs invalid":       runsPage(RunList{Invalid: true}),
		"runs refused":       runsPage(RunList{Refusal: &r}),
		"runs empty":         runsPage(RunList{}),
		"propose plain":      proposeFormView(proposeForm(false)),
		"Run":                Run(signedIn(), runPage(true)),
		"run plain":          runDocument(runPage(false)),
		"run building":       runDocument(RunPage{Number: "PR1", Building: true, Progress: "/payments/1/progress"}),
		"run refused lists":  runDocument(RunPage{Number: "PR1", PaymentsError: &r, ExclusionsError: &r}),
		"run empty lists":    runDocument(RunPage{Number: "PR1", Files: "/payments/1/files"}),
		"run own":            runActions(RunPage{Why: i18n.RunOwn}),
		"run form reject":    runFormView(RunForm{Verb: RunReject, ID: "run-reject", Action: "/x", Text: "t", TextError: i18n.ActionReasonNeeded}),
		"run form transmit":  runFormView(RunForm{Verb: RunTransmit, ID: "file-1", Action: "/x", File: "f1"}),
		"approval approved":  approvalCard(approvalBlock(true)),
		"approval pending":   approvalCard(approvalBlock(false)),
		"payments":           paymentsTable([]PaymentView{paymentView(true), paymentView(false)}, ""),
		"FilesSection":       FilesSection(FilesView{Run: "/payments/1", Files: []BankFileView{fileView(true), fileView(false)}}),
		"files refused":      FilesSection(FilesView{Run: "/payments/1", Error: &r}),
		"files none":         FilesSection(FilesView{Run: "/payments/1"}),
		"FilesLink":          FilesLink("/payments/1/files"),
		"FilesPage":          FilesPage(signedIn(), FilesView{Run: "/payments/1", Files: []BankFileView{fileView(false)}}),
		"ProgressLink":       ProgressLink("/payments/1/progress"),
		"ProgressSection":    ProgressSection(progressView(true)),
		"progress plain":     ProgressSection(progressView(false)),
		"ProgressStatus":     ProgressStatus(progressView(true)),
		"ProgressPoll":       ProgressPoll(progressView(true)),
		"cancel":             cancelFormView(CancelForm{Action: "/x", CSRF: "c", Key: "k", Operation: "o1"}),
		"ProgressPage":       ProgressPage(signedIn(), progressView(true)),
		"OperationStatusTag": OperationStatusTag(Label{Key: i18n.OperationRunning}),
	}
}

// runRow is a run of the list: of a named company and house bank, or a
// plain one whose suppliers' payment methods choose the bank.
func runRow(full bool) RunRow {
	r := RunRow{Path: "/payments/1", Number: "PR100001", Status: Label{Key: i18n.RunStatusProposed}, RunDate: day, DueBy: day,
		Total: Money{Amount: "119.00", Currency: "EUR"}, ProposedBy: Name{Text: "Avery"}}
	if full {
		r.Company, r.Bank = "Acme GmbH", "MAIN"
	}
	return r
}

// runList is the list: everything, or a page of one run.
func runList(full bool) RunList {
	if !full {
		return RunList{Rows: []RunRow{runRow(false)}}
	}
	r := refusal()
	return RunList{Tabs: []StatusTab{{Label: i18n.InvoicesStatusAll, Path: "/payments", Current: true}},
		Filters: RunFilters{Companies: []Option{{Value: "c1", Text: "Acme"}}}, Rows: []RunRow{runRow(true), runRow(false)}, More: "/payments?page=t",
		Propose: new(proposeForm(true)), ProposeRefusal: &r}
}

// proposeForm is the propose form, with every error and the banks when
// failed, plain otherwise.
func proposeForm(failed bool) ProposeForm {
	f := ProposeForm{CSRF: "c", Key: "k", Companies: []Option{{Value: "c1", Text: "Acme", Selected: true}}, RunDate: "2026-04-15", DueBy: "2026-04-15"}
	if failed {
		f.Banks = []Option{{Value: "b1", Text: "MAIN", Selected: true}}
		f.Currency, f.CompanyError, f.CurrencyError, f.RunDateError, f.DueByError = "euro", i18n.ProposeCompanyNeeded, i18n.ProposeCurrencyInvalid,
			i18n.ActionDateInvalid, i18n.ActionDateInvalid
	}
	return f
}

// runPage is a run: with everything, or plain.
func runPage(full bool) RunPage {
	h := RunHeader{Status: Label{Key: i18n.RunStatusProposed}, Company: "Acme GmbH", Bank: "MAIN", RunDate: day, DueBy: day, Total: Money{Amount: "119.00", Currency: "EUR"}, ProposedBy: Name{Text: "Avery"}}
	if !full {
		h.Company, h.Bank = "", ""
		return RunPage{Number: "PR1", Header: h, Payments: []PaymentView{paymentView(false)}, Exclusions: []ExclusionView{exclusionView(false)}}
	}
	r := refusal()
	h.DecidedBy, h.DecidedAt = &Name{Text: "Blake"}, &day
	return RunPage{Number: "PR1", Header: h, Approval: new(approvalBlock(true)), Progress: "/payments/1/progress", Payments: []PaymentView{paymentView(true)},
		PaymentsMore: "/payments/1?payments_page=p", Exclusions: []ExclusionView{exclusionView(true)}, ExclusionsMore: "/payments/1?exclusions_page=e",
		Files: "/payments/1/files", Actions: []RunForm{{Verb: RunRelease, ID: "run-release", Action: "/x"}},
		Why: i18n.RunApprovalWaits, Done: i18n.RunDoneSubmitted, Refusal: &r}
}

// approvalBlock is a release's approval: approved, or pending.
func approvalBlock(approved bool) ReleaseApproval {
	a := ReleaseApproval{Status: Label{Key: i18n.ReleaseApprovalPending}, Requested: Money{Amount: "119.00", Currency: "EUR"}, Request: "/approvals/1",
		Pending: true}
	if approved {
		a.Status, a.Pending, a.ApprovedBy, a.ApprovedAt = Label{Key: i18n.ReleaseApprovalApproved}, false, &Name{Text: "Casey"}, &day
	}
	return a
}

// paymentView is a payment: a down payment with everything, or plain.
func paymentView(full bool) PaymentView {
	p := PaymentView{Supplier: "Supplier GmbH", Amount: Money{Amount: "119.00", Currency: "EUR"}, EndToEnd: "E2E", Items: 1}
	if full {
		p.Discount, p.Withholding, p.Method, p.DownPayment, p.Posted = &Money{Amount: "1.00", Currency: "EUR"}, &Money{Amount: "2.00", Currency: "EUR"}, "T", true, true
		p.Bank = "MAIN"
	}
	return p
}

// exclusionView is an exclusion: of a down payment request, or of a
// supplier's items.
func exclusionView(request bool) ExclusionView {
	ex := ExclusionView{Supplier: "Vendor Ltd", Reason: Label{Key: i18n.ExclusionNoBankAccount}, Amount: Money{Amount: "59.50", Currency: "EUR"}}
	if request {
		ex.DownPayment, ex.Reason = "2100000001", Label{Raw: "sanctions_hit"}
	}
	return ex
}

// fileView is a bank file: one to send with its method, or plain.
func fileView(open bool) BankFileView {
	f := BankFileView{Format: "pain.001.001.03", Status: Label{Key: i18n.FileStatusTransmitted}, Created: day}
	if open {
		f.Method, f.Status, f.Transmit = "T", Label{Key: i18n.FileStatusCreated}, &RunForm{Verb: RunTransmit, ID: "file-1", Action: "/x", File: "f1"}
	}
	return f
}

// progressView is an operation: running with everything, or stopped with
// its total unknown.
func progressView(full bool) ProgressView {
	v := ProgressView{Run: "/payments/1", Self: "/payments/1/progress", Kind: Label{Raw: "payments.other"}, Status: Label{Key: i18n.OperationFailed}, Done: 4}
	if !full {
		v.Resume = &RunForm{Verb: RunRelease, ID: "resume", Action: "/x"}
		return v
	}
	r, total := refusal(), int64(10)
	v.Kind, v.Status, v.Total, v.Running, v.Shown = Label{Key: i18n.OperationRelease}, Label{Key: i18n.OperationRunning}, &total, true, "d1"
	v.Error, v.Refusal, v.Cancel = &r, &r, &CancelForm{Action: "/x", Operation: "o1"}
	return v
}

// TestPaymentHelpers: each status has its tone, a rejection needs its
// reason, the list's path drops empty filters, and a value that is not
// there is the dash.
func TestPaymentHelpers(t *testing.T) {
	for name, tc := range map[string]struct {
		tone func(Label) string
		l    Label
		want string
	}{
		"run released":       {runTone, Label{Key: i18n.RunStatusReleased}, ds.Success},
		"run releasing":      {runTone, Label{Key: i18n.RunStatusReleasing}, ds.Info},
		"run failed":         {runTone, Label{Key: i18n.RunStatusFailed}, ds.Danger},
		"run raw":            {runTone, Label{Raw: "x"}, ds.Neutral},
		"file sent":          {fileTone, Label{Key: i18n.FileStatusAcknowledged}, ds.Success},
		"file queued":        {fileTone, Label{Key: i18n.FileStatusToSend}, ds.Info},
		"file refused":       {fileTone, Label{Key: i18n.FileStatusRejected}, ds.Danger},
		"file raw":           {fileTone, Label{Raw: "x"}, ds.Neutral},
		"approval approved":  {releaseTone, Label{Key: i18n.ReleaseApprovalApproved}, ds.Success},
		"approval pending":   {releaseTone, Label{Key: i18n.ReleaseApprovalPending}, ds.Warning},
		"approval rejected":  {releaseTone, Label{Key: i18n.ReleaseApprovalRejected}, ds.Danger},
		"approval withdrawn": {releaseTone, Label{Key: i18n.ReleaseApprovalWithdrawn}, ds.Neutral},
		"operation done":     {operationTone, Label{Key: i18n.OperationSucceeded}, ds.Success},
		"operation queued":   {operationTone, Label{Key: i18n.OperationQueued}, ds.Info},
		"operation failed":   {operationTone, Label{Key: i18n.OperationFailed}, ds.Danger},
		"operation cancel":   {operationTone, Label{Key: i18n.OperationCancelled}, ds.Neutral},
		"sheet done":         {operationKind, Label{Key: i18n.OperationSucceeded}, "success"},
		"sheet queued":       {operationKind, Label{Key: i18n.OperationQueued}, "warning"},
		"sheet cancel":       {operationKind, Label{Key: i18n.OperationCancelled}, "inactive"},
		"sheet raw":          {operationKind, Label{Raw: "x"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			if got := tc.tone(tc.l); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
	if !RunRequires(RunReject) || RunRequires(RunRelease) {
		t.Error("RunRequires: a rejection needs its reason, a release none")
	}
	if got := RunsPath(url.Values{"status": {""}, "legal_entity_id": {"c1"}}); got != "/payments?legal_entity_id=c1" {
		t.Errorf("RunsPath: got %q", got)
	}
	if got := RunsPath(url.Values{"status": {""}}); got != PaymentsPath {
		t.Errorf("RunsPath, nothing chosen: got %q", got)
	}
	ctx := locale(t)
	for name, c := range map[string]templ.Component{"amount": payOptional(nil), "data": payData(""), "code": payCode("")} {
		if got := markup(t, ctx, c); got != "–" {
			t.Errorf("no %s: got %q, want the dash", name, got)
		}
	}
}

// markup is the component as it is written.
func markup(t *testing.T, ctx context.Context, c templ.Component) string {
	t.Helper()
	var out bytes.Buffer
	if err := c.Render(ctx, &out); err != nil {
		t.Fatalf("render: %v", err)
	}
	return out.String()
}

// TestPaymentScreens: what the move to the design system must keep. A
// decision's form posts the CSRF token, the run's ETag as If-Match and
// its own idempotency key (a transmission its bank file too), with its
// button named by id; the release alone is the run's primary action and
// a rejection's reason is required; a cancellation names its operation;
// the propose form keeps its fields; the progress is polled inside its
// status region with the digest of what it shows; amounts carry every
// decimal and their currency's code.
func TestPaymentScreens(t *testing.T) {
	ctx := locale(t)
	hidden := func(name, value string) string {
		return `<input name="` + name + `" type="hidden" value="` + value + `">`
	}
	for name, tc := range map[string]struct {
		c    templ.Component
		want []string
		not  []string
	}{
		"release": {runFormView(RunForm{Verb: RunRelease, ID: "run-release", Action: "/payments/1/release", CSRF: "c1", ETag: "W3", Key: "k1"}),
			[]string{`action="/payments/1/release"`, `method="post"`, hidden(CSRFField, "c1") + hidden(FieldIfMatch, "W3") + hidden(FieldIdempotency, "k1"),
				`id="run-release-button"`, `erp-btn--primary`, `id="run-release-text"`, `name="comment"`}, []string{FieldBankFile, "aria-required"}},
		"reject": {runFormView(RunForm{Verb: RunReject, ID: "run-reject", Action: "/x", Text: "late", TextError: i18n.ActionReasonNeeded}),
			[]string{`id="run-reject-button"`, `aria-required="true"`, `aria-invalid="true"`, `id="run-reject-text-error"`, ">late</textarea>"}, []string{"erp-btn--primary"}},
		"submit": {runFormView(RunForm{Verb: RunSubmit, ID: "run-submit", Action: "/x"}), []string{`id="run-submit-button"`}, []string{"<textarea", "erp-btn--primary"}},
		"transmit": {runFormView(RunForm{Verb: RunTransmit, ID: "file-1", Action: "/x", ETag: "W1", Key: "k", File: "f1"}),
			[]string{hidden(FieldIfMatch, "W1") + hidden(FieldIdempotency, "k") + hidden(FieldBankFile, "f1"), `id="file-1-button"`}, []string{"erp-btn--primary"}},
		"cancel": {cancelFormView(CancelForm{Action: "/payments/1/cancel", CSRF: "c1", Key: "k1", Operation: "o1"}),
			[]string{`action="/payments/1/cancel"`, hidden(CSRFField, "c1") + hidden(FieldIdempotency, "k1") + hidden(FieldOperation, "o1"), `id="cancel-operation"`}, nil},
		"propose": {proposeFormView(proposeForm(true)),
			[]string{`action="/payments/propose"`, hidden(CSRFField, "c") + hidden(FieldIdempotency, "k"), `id="propose-company"`, `name="legal_entity_id"`,
				`id="propose-bank"`, `name="house_bank_id"`, `name="currency"`, `value="euro"`, `id="propose-rundate"`, `name="run_date"`, `id="propose-dueby"`,
				`name="due_by"`, `id="propose-currency-error"`, `erp-btn--primary`}, nil},
		"propose without banks": {proposeFormView(proposeForm(false)), []string{`id="propose-company"`}, []string{"propose-bank", "aria-invalid"}},
		"filters": {runFilters(RunFilters{Status: "proposed", Number: "PR1", Companies: []Option{{Value: "c1", Text: "Acme", Selected: true}}}),
			[]string{`method="get"`, `action="/payments"`, hidden("status", "proposed"), `name="legal_entity_id"`, `name="document_number"`, `value="PR1"`,
				`href="/payments?status=proposed"`}, []string{CSRFField}},
		"filters without companies": {runFilters(RunFilters{}), []string{`name="document_number"`}, []string{"legal_entity_id"}},
		"poll": {progressBody(progressView(true)),
			[]string{`role="status"><div class="erp-stack" hx-get="/payments/1/progress?part=status&amp;shown=d1" hx-swap="outerHTML" hx-trigger="every 2s"`,
				`<progress`, `max="10"`, `value="4"`, "4 of 10 done", `id="cancel-operation"`}, []string{"resume-button"}},
		"stopped": {progressBody(progressView(false)), []string{`role="status"`, "4 done", `id="resume-button"`, "payments.other"}, []string{"hx-get", "<progress", "cancel-operation"}},
		"lazy": {runDocument(runPage(true)), []string{`href="/payments/1/progress" hx-get="/payments/1/progress" hx-swap="outerHTML" hx-trigger="load"`,
			`href="/payments/1/files" hx-get="/payments/1/files" hx-swap="outerHTML" hx-trigger="load"`, `href="/payments/1?payments_page=p"`,
			`href="/payments/1?exclusions_page=e"`, `href="/approvals/1"`, `119.00<small translate="no">EUR</small>`, "sanctions_hit", "2100000001"}, nil},
		"runs": {runsPage(runList(true)), []string{`href="/payments/1"`, "PR100001", `href="/payments?page=t"`, `aria-current="page"`,
			`119.00<small translate="no">EUR</small>`, `id="refusal-title"`}, nil},
		"files": {FilesSection(FilesView{Files: []BankFileView{fileView(true), fileView(false)}}), []string{"pain.001.001.03", `id="file-1-button"`, hidden(FieldBankFile, "f1")}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			got := markup(t, ctx, tc.c)
			for _, want := range tc.want {
				if !strings.Contains(got, want) {
					t.Errorf("want %q in %q", want, got)
				}
			}
			for _, not := range tc.not {
				if strings.Contains(got, not) {
					t.Errorf("want no %q in %q", not, got)
				}
			}
		})
	}
	if got := markup(t, ctx, runDocument(runPage(true))); strings.Count(got, "erp-btn--primary") != 1 {
		t.Errorf("a run's page: got %d primary buttons, want the release alone", strings.Count(got, "erp-btn--primary"))
	}
}

// bankComponents are the bank statement screens' components (T73g), with
// the variants their branches need.
func bankComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"Statements":         Statements(signedIn(), statementList(true)),
		"statements plain":   statementsContent(statementList(false)),
		"statements invalid": statementsContent(StatementList{Invalid: true}),
		"statements refused": statementsContent(StatementList{Refusal: &r}),
		"statements empty":   statementsContent(StatementList{Filter: BankFilter{Banks: []Option{}}}),
		"HouseBankItem":      HouseBankItem(HouseBank{Code: "MAIN", Account: "•••• 3000", Currency: "EUR", Company: "Acme", Inactive: true}),
		"house bank plain":   HouseBankItem(HouseBank{Code: "MAIN", Account: "•••• 3000", Currency: "EUR"}),
		"BankFilterForm": BankFilterForm(BankFilter{Status: "gap", Banks: []Option{{Value: "b1", Text: "MAIN", Selected: true}},
			Companies: []Option{{Value: "c1", Text: "Acme", Selected: true}}}),
		"bank filter companies":    BankFilterForm(BankFilter{Companies: []Option{{Value: "c1", Text: "Acme"}}}),
		"StatementCard":            StatementCard(statementRow(true)),
		"statement card plain":     StatementCard(statementRow(false)),
		"StatementStatusTag":       StatementStatusTag(Label{Key: i18n.StatementStatusGap}),
		"statement status raw":     StatementStatusTag(Label{Raw: "in_review"}),
		"amountOn":                 amountOn(Money{Amount: "1.00", Currency: "EUR"}, day),
		"UploadFormView":           UploadFormView(uploadForm(true)),
		"upload plain":             UploadFormView(uploadForm(false)),
		"Statement":                Statement(signedIn(), statementPage(true)),
		"statement plain":          statementContent(statementPage(false)),
		"statement no lines":       statementContent(StatementPage{Why: i18n.StatementReconciledWhy}),
		"LinePayments":             LinePayments(signedIn(), paymentSearch(true)),
		"search without a form":    PaymentSearchBody(paymentSearch(false)),
		"search refused":           PaymentResultsView(PaymentResults{Refusal: new(refusal())}),
		"search invalid":           PaymentResultsView(PaymentResults{Invalid: i18n.FilterDateInvalid}),
		"search empty":             PaymentResultsView(PaymentResults{}),
		"foundText":                foundText(found()),
		"lineMatchForm":            lineMatchForm(matchForm(true)),
		"linePaymentsContent":      linePaymentsContent(paymentSearch(true)),
		"PaymentFilterForm":        PaymentFilterForm(paymentSearch(true).Filter),
		"RulesFormView":            RulesFormView(LineForm{Verb: "rules", ID: "r", Action: "/s/rules"}),
		"search only":              MatchFormView(MatchForm{LineForm: LineForm{Verb: LineMatch, Line: 1, ID: "l", Action: "/x"}, Search: "/s"}),
		"doneMessage":              doneMessage(i18n.LineDonePosted, 2),
		"done without a line":      doneMessage(i18n.LineDonePosted, 0),
		"LineCard":                 LineCard(lineView(true)),
		"line decided":             LineCard(lineView(false)),
		"LineStatusTag":            LineStatusTag(Label{Key: i18n.LineStatusPosted}),
		"MatchBlock":               MatchBlock(matchInfo(true)),
		"match block plain":        MatchBlock(matchInfo(false)),
		"TargetItem":               TargetItem(Target{Candidate: 2, Payment: "p1", BankFile: "f1"}, true),
		"target payment":           TargetItem(Target{Candidate: 1, Payment: "p1"}, false),
		"target rule":              TargetItem(Target{Candidate: 1, Rule: "NCHG", RuleText: "Bank charges"}, false),
		"target rule bare":         TargetItem(Target{Candidate: 1, Rule: "NCHG"}, false),
		"target incoming":          TargetItem(Target{Candidate: 1, Incoming: true}, false),
		"target none":              TargetItem(Target{Candidate: 1}, false),
		"LineFormView":             LineFormView(LineForm{Verb: LinePost, Line: 2, ID: "line-2-post", Action: "/x", Text: "t", Date: "d", TextError: i18n.LinePostReasonNeeded, DateError: i18n.ActionDateInvalid, Open: true}),
		"line form plain":          LineFormView(LineForm{Verb: LineReject, Line: 2, ID: "line-2-reject", Action: "/x"}),
		"MatchFormView":            MatchFormView(matchForm(true)),
		"match form plain":         MatchFormView(matchForm(false)),
		"ChoiceItem":               ChoiceItem("c", Choice{Value: "payments:p1,p2", Kind: ChoicePayments, Number: 1, Payments: []string{"p1", "p2"}}, "payments:p1,p2"),
		"choice rule":              ChoiceItem("c", Choice{Value: "rule:NCHG", Kind: ChoiceRule, Rule: "NCHG", RuleText: "Bank charges"}, ""),
		"choice incoming":          ChoiceItem("c", Choice{Value: ChoiceIncoming, Kind: ChoiceIncoming}, ""),
		"Reconciliation":           Reconciliation(signedIn(), reconPage(true)),
		"reconciliation plain":     reconciliationContent(reconPage(false)),
		"reconciliation refused":   reconciliationContent(ReconciliationPage{Refusal: &r}),
		"reconciliation none":      reconciliationContent(ReconciliationPage{Summary: &ReconSummary{}}),
		"ReconFilterForm":          ReconFilterForm(ReconFilters{Path: "/r", From: "x", FromError: i18n.FilterDateInvalid, Statuses: []KeyOption{{Value: "posted", Label: i18n.LineStatusPosted, Selected: true}}}),
		"ReconSummaryView":         ReconSummaryView(*reconPage(true).Summary),
		"recon summary plain":      ReconSummaryView(ReconSummary{Statements: 0}),
		"CountsList":               CountsList([]Count{{Status: Label{Key: i18n.LineStatusUnmatched}, N: 2}}),
		"unexplained":              unexplained(Money{Amount: "-5.00", Currency: "EUR"}),
		"ReconStatementCard":       ReconStatementCard(reconPage(true).Statements[0]),
		"recon statement no lines": ReconStatementCard(ReconStatement{Path: "/s", Ref: "S1", Anchor: "statement-1", Figures: figures(false)}),
		"ReconLinesTable":          ReconLinesTable("s", reconPage(true).Statements[0].Lines),
		"ReconLineRow":             ReconLineRow(reconPage(true).Statements[0].Lines[0]),
		"recon line approval":      ReconLineRow(ReconLine{No: 2, Amount: Money{Amount: "1.00", Currency: "EUR"}, Status: Label{Raw: "x"}, Approval: "/approvals/1"}),
		"recon line bare":          ReconLineRow(ReconLine{No: 3, Amount: Money{Amount: "1.00", Currency: "EUR"}, Status: Label{Raw: "x"}}),
	}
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

// uploadForm is the upload form, with every error when failed.
func uploadForm(failed bool) UploadForm {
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
		Rows: []StatementRow{statementRow(true), statementRow(false)}, More: "/bank?page=t", Upload: new(uploadForm(true)),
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

// matchForm is a manual match: refused with every kind of choice, or
// plain.
func matchForm(failed bool) MatchForm {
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
		f := matchForm(false)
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
	l.Manual = new(matchForm(false))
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

// invoiceRow is a queue's invoice, an agent's capture when agent is true.
func invoiceRow(agent bool) InvoiceRow {
	r := InvoiceRow{Path: "/invoices/1", Number: "SI100001", Reference: "INV-1", Supplier: Supplier{ID: "s1", Number: "BP1", Name: "Northwind"},
		FilterPath: "/invoices?supplier_id=s1", Company: "Acme GmbH", Date: day, Gross: Money{Amount: "119.00", Currency: "EUR"},
		Status: Label{Key: i18n.InvoiceStatusOnHold}, Kind: Label{Key: i18n.InvoiceKindMemo, Raw: "credit_memo"}, HoldReason: "Three-way match"}
	if agent {
		r.Agent = &Name{Text: "Capturer", Agent: true}
	}
	return r
}

func invoiceList() InvoiceList {
	return InvoiceList{Tabs: []StatusTab{{Label: i18n.InvoicesStatusAll, Path: "/invoices", Current: true}},
		Filters: InvoiceFilters{Status: "on_hold", Number: "SI1"}, Companies: []Option{{Value: "c1", Text: "Acme"}},
		Rows: []InvoiceRow{invoiceRow(true), invoiceRow(false)}, More: "/invoices?page=t"}
}

// recommendation is an agent's recommendation, open with its form or
// decided.
func recommendation(open bool) RecommendationView {
	r := RecommendationView{Kind: Label{Key: i18n.RecKindVariance}, Content: "Approve: <b>ok</b>", Agent: Name{Text: "AP agent", Agent: true}, At: day,
		Outcome: Label{Key: i18n.RecOpen}}
	if open {
		r.Decide = &RecommendationForm{Action: "/x", ID: "r1", CSRF: "c", ETag: `"1"`, Key: "k"}
		return r
	}
	r.Outcome, r.DecidedBy = Label{Key: i18n.RecIgnored}, &Name{Text: "Avery"}
	return r
}

// invoicePage is an invoice's page: on hold on an order with everything,
// or on accounts with nothing.
func invoicePage(full bool) InvoicePage {
	if !full {
		return InvoicePage{Number: "SI2", Header: InvoiceHeader{Status: Label{Raw: "new"}, Kind: Label{Raw: "invoice"}, Source: Label{Raw: "edi"},
			NoOrder: true}, Why: i18n.ActionsNone}
	}
	posting := day
	r := refusal()
	return InvoicePage{Number: "SI1", Header: InvoiceHeader{Supplier: Supplier{ID: "s1", Name: "N", Number: "BP1"}, Reference: "INV-1", Company: "Acme",
		Kind: Label{Key: i18n.InvoiceKindInvoice}, Status: Label{Key: i18n.InvoiceStatusOnHold}, HoldReason: "Variance", Date: day, PostingDay: &posting,
		TaxDay: &posting, Gross: Money{Amount: "1.00", Currency: "EUR"}, Tax: Money{Amount: "0.00", Currency: "EUR"},
		Source: Label{Key: i18n.InvoiceSourceCapture}, EnteredBy: Name{Text: "Capturer", Agent: true}, Exception: "/approvals/1"},
		AgentMade: true, Lines: []Line{{No: 1, OrderItem: 1, Quantity: "1", Unit: "EA", Amount: Money{Amount: "1.00", Currency: "EUR"}, TaxCode: "V1"}},
		HasOrder: true, Match: &MatchView{When: day, By: Name{Text: "A"}, Config: 1, Issues: []Issue{{Label: Label{Key: i18n.MatchIssuePrice}, Line: 1, Message: "m"}}},
		Order: "/invoices/1/order", Document: "/invoices/1/document", Recs: []RecommendationView{recommendation(true), recommendation(false)}, RecsShown: true,
		Actions: []ActionForm{{Verb: ActMatch, Action: "/x"}, {Verb: ActRelease, Action: "/y"}}, Pending: true, Done: i18n.InvoiceDoneMatched, Refusal: &r}
}

// taxFigures are a refused tax's figures.
func taxFigures() *TaxFigures {
	eur := func(a string) Money { return Money{Amount: a, Currency: "EUR"} }
	return &TaxFigures{Stated: eur("20.00"), Calculated: eur("19.00"), Codes: []CodeTax{{Code: "V1", Tax: eur("19.00")}}}
}

// invoiceForm is a change form: refused, with errors on its fields and a
// line on an order item whose field the API refused; or as opened.
func invoiceForm(refused bool) InvoiceForm {
	f := InvoiceForm{Action: "/invoices/1/edit", Back: "/invoices/1", Number: "SI1", Currency: "EUR", Reference: "R", InvoiceDate: "2026-03-10",
		Gross: "1.00", Tax: "0.00", Items: []ItemInput{{No: 1, Unit: "EA", Quantity: "1", Amount: "1.00"}}}
	if refused {
		r := refusal()
		f.Refusal, f.LinesError = &r, i18n.InvoiceEditLinesChanged
		f.Errors = map[string]i18n.Key{FieldGross: i18n.EntryAmountInvalid}
		f.Items[0].OrderItem, f.Items[0].From, f.Items[0].Focus, f.HasOrder = "1", 1, true, true
		f.Opened = []map[string]string{{FieldItemQuantity: "1", FieldItemUnit: "EA", FieldItemAmount: "1.00"}}
		f.Accounts = []Option{{Value: "6000", Text: "6000 Fees"}}
		f.Items[0].Errors = map[string]i18n.Key{FieldItemQuantity: i18n.InvoiceEditQuantityInvalid}
		f.Items[0].Refused = []FieldRefusal{{Field: ItemFieldLabel("tax_code"), Reason: "unknown"}}
	}
	return f
}

// orderView is an order with its items and a receipt, or a refusal.
func orderView(refused bool) OrderView {
	if refused {
		return OrderView{Back: "/invoices/1", Refusal: &Refusal{ID: "o", Title: i18n.OrderRefusedTitle, Code: "x.y"}}
	}
	return OrderView{Back: "/invoices/1", Header: OrderHeader{Number: "PO1", Status: Label{Raw: "released"}, Date: day, Total: Money{Amount: "1.00", Currency: "EUR"}},
		Items:    []OrderItemView{{No: 1, Description: "Paper", Ordered: "10", Received: "10", Unit: "EA", Price: Money{Amount: "1.00", Currency: "EUR"}}},
		Receipts: []ReceiptView{{Number: "GR1", Date: day, OrderItem: 1, Quantity: "10", Unit: "EA"}}}
}

var day = time.Date(2026, 10, 22, 9, 30, 0, 0, time.UTC)

// approval is a request, an agent's when agent is true.
func approval(agent bool) Approval {
	return Approval{Path: "/approvals/1", Title: "Requisition PR1", Kind: Label{Key: i18n.ObjectRequisition}, Status: Label{Key: i18n.StatusPending},
		Amount: &Money{Amount: "12000.00", Currency: "EUR"}, Requester: Name{Text: "Avery", Agent: agent}, Requested: day, Step: 1, StepCount: 2,
		ObjectID: "0192"}
}

func inboxFull() InboxPage {
	return InboxPage{Approvals: []Approval{approval(true), approval(false)}, More: "/approvals?page=t", Done: i18n.InboxDoneApproved,
		Barred: []string{"workflow.request.decide"}}
}

func refusal() Refusal {
	return Refusal{Title: i18n.RefusalTitle, Message: i18n.ProblemSoD, Code: "identity.sod_conflict", Trace: "abc", Barred: []string{"a.b"}}
}

func forms() DecideForms {
	return DecideForms{Action: "/approvals/1", CSRF: "c", ETag: `"1"`, ApproveKey: "k1", RejectKey: "k2", Comment: "ok", ReasonError: i18n.DecideReasonNeeded}
}

// requestPage is a request's page: open to decide, with a refusal and
// decisions, or decided, with none.
func requestPage(open bool) RequestPage {
	if !open {
		return RequestPage{Approval: approval(false), Why: i18n.DecideClosed}
	}
	r := refusal()
	return RequestPage{Approval: approval(true), Steps: []Step{{No: 1, Required: 1, Approvals: 0, Current: true}},
		Decisions: []Decision{{Label: Label{Key: i18n.StatusApproved}, By: Name{Text: "B"}, At: day}}, Decide: new(forms()), Refusal: &r}
}

// ownRequest is the requester's own pending request, kept after a step-up.
func ownRequest() RequestPage {
	f := forms()
	return RequestPage{Approval: approval(false), Why: i18n.DecideOwn, Withdraw: &f, Kept: true, ObjectNote: i18n.ObjectNoSummary}
}

func locale(t *testing.T) context.Context {
	t.Helper()
	c, err := i18n.Load(false)
	if err != nil {
		t.Fatal(err)
	}
	return templ.WithNonce(i18n.With(context.Background(), c.Default()), "nonce-value")
}

// TestComponentsRender renders every component as a page would (into a
// plain writer, also with nil children) and then into a writer that refuses its first, second, …
// write until one succeeds, so every write's error path in the generated
// code runs and returns the error; and with a cancelled context, which
// every component refuses before writing.
func TestComponentsRender(t *testing.T) {
	ctx := locale(t)
	size := templruntime.DefaultBufferSize
	// One byte: every write reaches the failing writer at once.
	templruntime.DefaultBufferSize = 1
	t.Cleanup(func() { templruntime.DefaultBufferSize = size })
	for name, c := range components() {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer
			if err := c.Render(ctx, &out); err != nil || out.Len() == 0 {
				t.Fatalf("render: %v, %d bytes", err, out.Len())
			}
			// templ's generated code replaces nil children with none.
			if err := c.Render(templ.WithChildren(ctx, nil), &out); err != nil {
				t.Errorf("render with nil children: %v", err)
			}
			if err := c.Render(ctx, &failAfter{}); !errors.Is(err, errWrite) {
				t.Errorf("render into a refusing writer: got %v, want the write's error", err)
			}
			cancelled, cancel := context.WithCancel(ctx)
			cancel()
			if err := c.Render(cancelled, &out); !errors.Is(err, context.Canceled) {
				t.Errorf("cancelled: got %v, want context.Canceled", err)
			}
			for n := 0; ; n++ {
				if n > 40000 {
					t.Fatal("no render succeeded within 40000 writes")
				}
				var b templruntime.Buffer
				b.Reset(&failAfter{n: n})
				err := c.Render(ctx, &b)
				if err == nil {
					err = b.Flush()
				}
				if err == nil {
					break
				}
				if !errors.Is(err, errWrite) {
					t.Fatalf("write %d: got %v, want the write's error", n, err)
				}
			}
		})
	}
}

// attr is the value of an element's attribute.
func attr(n *html.Node, key string) (string, bool) {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val, true
		}
	}
	return "", false
}

// find is the first element with tag below n.
func find(n *html.Node, tag string) *html.Node {
	if n.Type == html.ElementNode && n.Data == tag {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if f := find(c, tag); f != nil {
			return f
		}
	}
	return nil
}

func parse(t *testing.T, ctx context.Context, c templ.Component) *html.Node {
	t.Helper()
	var out bytes.Buffer
	if err := c.Render(ctx, &out); err != nil {
		t.Fatal(err)
	}
	doc, err := html.Parse(&out)
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

// signedIn is a signed-in person's shell.
func signedIn() Shell {
	s := shell()
	s.Person = &Person{CSRF: "token-1"}
	// One screen's row: every page is rendered write by write, and the
	// navigation is part of each.
	s.Nav = NavFor(func(p string) bool { return p == "workflow.request.read" })
	return s
}

// continuing is a continue page's shell.
func continuing() Shell {
	s := shell()
	s.Continue = "/health?x=1"
	return s
}

// TestSignedInLayout: a signed-in person's page has the sign-out form
// with the CSRF token, which htmx also sends as a header; a continue page
// goes on to its path at once; a page before sign-in has neither.
func TestSignedInLayout(t *testing.T) {
	ctx := locale(t)
	doc := parse(t, ctx, Home(signedIn(), HomePage{}))
	form := find(doc, "form")
	if got, _ := attr(form, "action"); got != "/logout" {
		t.Errorf("sign-out form: action %q", got)
	}
	if got, _ := attr(find(form, "input"), "value"); got != "token-1" {
		t.Errorf("sign-out form: token %q", got)
	}
	if got, _ := attr(find(doc, "body"), "hx-headers"); got != `{"X-CSRF-Token":"token-1"}` {
		t.Errorf("htmx headers: got %q", got)
	}
	cont := parse(t, ctx, Continue(continuing()))
	var refresh string
	walkAll(cont, func(n *html.Node) {
		if v, _ := attr(n, "http-equiv"); n.Data == "meta" && v == "refresh" {
			refresh, _ = attr(n, "content")
		}
	})
	if refresh != "0;url=/health?x=1" {
		t.Errorf("continue: refresh %q", refresh)
	}
	plain := parse(t, ctx, SignIn(shell(), SignInForm{}))
	if _, ok := attr(find(plain, "body"), "hx-headers"); ok {
		t.Error("before sign-in: htmx headers set")
	}
	walkAll(parse(t, ctx, SignIn(shell(), SignInForm{Code: "x", Error: i18n.SignInInvalid})), func(n *html.Node) {
		if id, _ := attr(n, "id"); id != "code" {
			return
		}
		invalid, _ := attr(n, "aria-invalid")
		described, _ := attr(n, "aria-describedby")
		if invalid != "true" || described != "code-hint code-error" {
			t.Errorf("the code with an error: aria-invalid %q, aria-describedby %q", invalid, described)
		}
	})
}

func walkAll(n *html.Node, fn func(*html.Node)) {
	fn(n)
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		walkAll(c, fn)
	}
}

func TestLayout(t *testing.T) {
	doc := parse(t, locale(t), Home(shell(), HomePage{}))
	root := find(doc, "html")
	for key, want := range map[string]string{"lang": "en", "dir": "ltr"} {
		if got, _ := attr(root, key); got != want {
			t.Errorf("html %s: got %q, want %q", key, got, want)
		}
	}
	var scripts, sheets, current []string
	walkAll(doc, func(n *html.Node) {
		src, _ := attr(n, "src")
		nonce, _ := attr(n, "nonce")
		_, deferred := attr(n, "defer")
		href, _ := attr(n, "href")
		rel, _ := attr(n, "rel")
		switch {
		case n.Data == "script":
			scripts = append(scripts, fmt.Sprint(src, " ", nonce, " ", deferred))
		case n.Data == "link" && rel == "stylesheet":
			sheets = append(sheets, href)
		}
		if v, _ := attr(n, "aria-current"); v == "page" && n.Data == "a" {
			current = append(current, href)
		}
	})
	// The design system's script runs before the page is drawn (the theme);
	// htmx is deferred. Both carry the response's nonce.
	if want := []string{"/static/js/erpds.0.js nonce-value false", "/static/vendor/htmx.0.js nonce-value true"}; !slices.Equal(scripts, want) {
		t.Errorf("scripts: got %v, want %v", scripts, want)
	}
	// A screen built from the design system does not load the stylesheet of
	// the screens not yet moved; one of those does, after the design system's.
	if want := []string{"/static/css/tokens.0.css", "/static/css/erpds.0.css"}; !slices.Equal(sheets, want) {
		t.Errorf("a screen's stylesheets: got %v, want %v", sheets, want)
	}
	if got := sheetsOf(parse(t, locale(t), StatusPage(shell(), Status{}))); !slices.Equal(got, []string{"/static/css/tokens.0.css", "/static/css/erpds.0.css", "/static/css/workspace.0.css"}) {
		t.Errorf("a screen not yet moved: stylesheets %v", got)
	}
	if !slices.Equal(current, []string{"/"}) {
		t.Errorf("the current page's navigation entry: got %v, want / alone", current)
	}
	if got := find(doc, "title").FirstChild.Data; got != "Your workspace – ERP workspace" {
		t.Errorf("title: got %q", got)
	}
}

// TestGallery: the developer page shows every exhibit inside the shell,
// as a screen of the design system. Its parts' write errors are the ds
// package's tests'; the whole page is too long to refuse write by write.
func TestGallery(t *testing.T) {
	doc := parse(t, locale(t), Gallery(shell()))
	sections := 0
	walkAll(doc, func(n *html.Node) {
		if n.Data != "section" {
			return
		}
		if class, _ := attr(n.Parent, "class"); class == "erp-gallery" {
			sections++
		}
	})
	if want := len(ds.Gallery()); sections != want {
		t.Errorf("exhibits: got %d sections, want %d", sections, want)
	}
	if got := sheetsOf(doc); len(got) != 2 {
		t.Errorf("stylesheets: got %v, want the design system's two", got)
	}
}

// sheetsOf are the stylesheets a page links, in order.
func sheetsOf(doc *html.Node) []string {
	var out []string
	walkAll(doc, func(n *html.Node) {
		if rel, _ := attr(n, "rel"); n.Data == "link" && rel == "stylesheet" {
			href, _ := attr(n, "href")
			out = append(out, href)
		}
	})
	return out
}

// TestNoLocale: outside a request with a locale the page still says its
// language, English, and shows keys rather than failing.
func TestNoLocale(t *testing.T) {
	doc := parse(t, context.Background(), Tag(i18n.TagPlanned, "success"))
	strong := find(doc, "strong")
	if got, _ := attr(strong, "class"); got != "tag tag--success" {
		t.Errorf("class: got %q, want tag tag--success", got)
	}
	if got := strong.FirstChild.Data; got != string(i18n.TagPlanned) {
		t.Errorf("text: got %q, want the key", got)
	}
}

func TestStatusRows(t *testing.T) {
	ctx := locale(t)
	for name, tc := range map[string]struct {
		st   Status
		want string
	}{
		"revision":    {Status{Version: "v1", Revision: "abc123"}, "abc123"},
		"no revision": {Status{Version: "v1"}, "Not recorded"},
	} {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer
			if err := statusRows(tc.st)[3].Value.Render(ctx, &out); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(out.String(), tc.want) {
				t.Errorf("revision row: got %q, want %q in it", out.String(), tc.want)
			}
		})
	}
}

// TestLinksSanitised: a link templ cannot trust is replaced.
func TestLinksSanitised(t *testing.T) {
	if got := link("javascript:alert(1)", "")["href"]; got != "about:invalid#TemplFailedSanitizationURL" {
		t.Errorf("href: got %v, want templ's replacement", got)
	}
}

// TestEscaped: values are escaped, never markup.
func TestEscaped(t *testing.T) {
	var out bytes.Buffer
	if err := Value(`<script>alert("x")</script>`).Render(context.Background(), &out); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); strings.Contains(got, "<script>") {
		t.Errorf("got %q, want it escaped", got)
	}
}

// TestStatusKind: a status's tag colour.
func TestStatusKind(t *testing.T) {
	for k, want := range map[i18n.Key]string{i18n.StatusApproved: "success", i18n.StatusRejected: "inactive", i18n.StatusCancelled: "inactive",
		i18n.StatusPending: "", "": ""} {
		if got := statusKind(Label{Key: k}); got != want {
			t.Errorf("%s: got %q, want %q", k, got, want)
		}
	}
}

// TestAmountWithoutLocale: outside a request with a locale an amount is
// the API's.
func TestAmountWithoutLocale(t *testing.T) {
	var out bytes.Buffer
	if err := amount(Money{Amount: "1.00", Currency: "EUR"}).Render(context.Background(), &out); err != nil || out.String() != "1.00 EUR" {
		t.Errorf("got %q, %v", out.String(), err)
	}
}

// TestNavFor: each screen's row joins the navigation of a person who may
// read it, under its module, between home and the service's status; a
// module without screens is named and is no link; before sign-in the
// public rows alone are shown.
func TestNavFor(t *testing.T) {
	paths := func(nav []ds.NavRow) string {
		var out []string
		for _, n := range nav {
			if n.Path != "" {
				out = append(out, n.Path)
			}
		}
		return strings.Join(out, " ")
	}
	for name, tc := range map[string]struct {
		permission string
		want       string
	}{
		"none":      {"", "/ /health"},
		"approvals": {"workflow.request.read", "/ /approvals /health"},
		"invoices":  {"payables.invoice.read", "/ /invoices /health"},
		"bank":      {"payments.statement.read", "/ /bank /reports /health"},
		"payments":  {"payments.run.read", "/ /payments /health"},
		"close":     {"ledger.period.read", "/ /close /health"},
		"journal":   {"ledger.entry.read", "/ /journal /reports /health"},
		"audit":     {"audit.event.read", "/ /reports /health"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := paths(NavFor(func(p string) bool { return p == tc.permission })); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
	if got := paths(NavFor(func(string) bool { return true })); got != "/ /approvals /invoices /bank /payments /journal /close /reports /health" {
		t.Errorf("every permission: got %q", got)
	}
	if got := paths(Shell{}.shell(true).Nav); got != "/ /health" {
		t.Errorf("before sign-in: got %q, want the public rows", got)
	}
	seen := map[string]bool{}
	for _, row := range Navigation {
		if !ds.HasIcon(row.Icon) {
			t.Errorf("%s: icon %q is not in the design system's set", row.Path, row.Icon)
		}
		if row.Path == "" && (row.Label != row.Module || len(row.Any) > 0 || row.Public) {
			t.Errorf("%s: a module without screens is its name alone", row.Label)
		}
		if row.Path != "" && seen[row.Path] {
			t.Errorf("%s: listed twice", row.Path)
		}
		seen[row.Path] = true
	}
}

// TestDecideFormFields: a form's comment names its hint and error, and is
// marked invalid with one.
func TestDecideFormFields(t *testing.T) {
	doc := parse(t, locale(t), DecideForm(forms(), false))
	ta := find(doc, "textarea")
	for key, want := range map[string]string{"id": "reject-reason", "name": "comment", "aria-describedby": "reject-reason-hint reject-reason-error", "aria-invalid": "true"} {
		if got, _ := attr(ta, key); got != want {
			t.Errorf("textarea %s: got %q, want %q", key, got, want)
		}
	}
	if got, _ := attr(find(doc, "form"), "action"); got != "/approvals/1/reject" {
		t.Errorf("action: got %q", got)
	}
}

// TestBankHelpers: an account is shown by its last four characters
// alone; the list's path drops empty filters; each status has its colour.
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
	for l, want := range map[Label]string{{Key: i18n.LineStatusPosted}: "success", {Key: i18n.LineStatusExcluded}: "inactive",
		{Key: i18n.LineStatusPending}: "warning", {Key: i18n.LineStatusProposed}: "warning", {Raw: "x"}: ""} {
		if got := lineKind(l); got != want {
			t.Errorf("lineKind(%v): got %q, want %q", l, got, want)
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
