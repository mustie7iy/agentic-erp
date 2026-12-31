package ui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"runtime"
	"slices"
	"strconv"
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

// WriteString takes a template's string in one write and leaves its last
// byte to templ's buffer (a bufio.Writer, one byte long in these tests),
// which hands that byte over at the template's next write: so every write
// of the generated code reaches this writer, a write of a single byte too,
// and can be refused. Without this method the buffer hands a string over
// byte by byte, with the same effect and one rendering for each byte of a
// page rather than two for each of its writes (the statement page: 23,728
// renderings where 2,895 do), and a race run of this package took some 20
// minutes once the design system's shell was around every page (batch 115).
// The short count without an error is what bufio's WriteString goes on
// from; were that to change, the coverage gate would show the paths lost.
func (f *failAfter) WriteString(s string) (int, error) {
	if f.n == 0 {
		return 0, errWrite
	}
	f.n--
	return len(s) - 1, nil
}

func shell() Shell {
	return Shell{Title: i18n.HomeTitle, Current: "/", CSS: "/static/css/workspace.0.css", Script: "/static/vendor/htmx.0.js",
		Design: Design{Tokens: "/static/css/tokens.0.css", CSS: "/static/css/erpds.0.css", Script: "/static/js/erpds.0.js"}}
}

// components are every component, rendered alone.
func components() map[string]templ.Component {
	out := map[string]templ.Component{
		"Layout":          Layout(shell(), Value("content")),
		"SummaryList":     SummaryList([]Row{{Key: i18n.StatusState, Value: Value("v")}}),
		"Tag":             Tag(i18n.TagPlanned, ""),
		"ButtonLink":      ButtonLink("/", i18n.NotFoundHome),
		"Code":            Code("v1.0.0"),
		"Paragraph":       Paragraph(i18n.ReconStatements, 2),
		"Home":            Home(signedIn(), HomePage{Companies: []string{"Acme GmbH"}}),
		"home alone":      homePage(HomePage{}),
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
		"Fact":            Fact(i18n.ApprovalKind, Value("v")),
		"Amount":          Amount(Money{Amount: "1.00", Currency: "EUR"}),
		"Barred":          Barred(i18n.InboxBarredBody, []string{"a.b", "c.d"}),
		"RefusalNotice":   RefusalNotice(refusal()),
		"refusal other":   RefusalNotice(Refusal{Title: i18n.RefusalTitle, Fallback: "Gone", Code: "x.y"}),
		// The supplier invoices (T73e), on the design system (ADR-0085), and
		// the sheet's helpers the page of a refusal alone still uses.
		"HeaderCell":         HeaderCell(i18n.LineNo),
		"IssueItem":          IssueItem(Issue{Label: Label{Key: i18n.MatchIssuePrice}, Line: 1, Message: "m"}),
		"issue bare":         IssueItem(Issue{Label: Label{Raw: "new_issue"}, Message: "m"}),
		"RefusalPage":        RefusalPage(shell(), i18n.DocumentTitle, "/invoices/1", i18n.OrderBack, refusal()),
		"refusalPageContent": refusalPageContent(i18n.DocumentTitle, "/invoices/1", i18n.OrderBack, refusal()),
		"tax refused":        RefusalNotice(Refusal{Title: i18n.InvoiceRefusedTitle, Code: "payables.tax_mismatch", Tax: taxFigures()}),
		"TaxFiguresView":     TaxFiguresView("r", *taxFigures()),
		"match outdated":     RefusalNotice(Refusal{Title: i18n.InvoiceRefusedTitle, Code: "payables.match_outdated", Issues: []Issue{{Label: Label{Key: i18n.MatchIssueQuantity}, Line: 1, Message: "m"}}}),
	}
	for name, c := range invoiceComponents() {
		out[name] = c
	}
	for name, c := range bankComponents() {
		out[name] = c
	}
	for name, c := range paymentComponents() {
		out[name] = c
	}
	for name, c := range approvalComponents() {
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
	// The Finance lanes of batch 117, each in its own test file.
	for _, lane := range []func() map[string]templ.Component{consolidationComponents, cashComponents, closingComponents, supplierComponents,
		masterdataComponents, taxComponents, yearEndComponents, clearingComponents} {
		for name, c := range lane() {
			out[name] = c
		}
	}
	// The Purchasing lanes of batch 118, each in its own test file.
	for _, lane := range []func() map[string]templ.Component{purchaseOrderComponents, orderFormComponents, goodsReceiptComponents,
		requisitionComponents, rfqComponents, contractComponents, orderChangeComponents, spendComponents} {
		for name, c := range lane() {
			out[name] = c
		}
	}
	// The Sales lanes of batch 119, each in its own test file.
	for _, lane := range []func() map[string]templ.Component{customerComponents, quotationComponents, salesOrderComponents,
		orderEntryComponents, billingComponents, arInvoiceComponents, arReceiptComponents, receivableComponents, collectionComponents,
		returnsComponents} {
		for name, c := range lane() {
			out[name] = c
		}
	}
	// The Stock and supply lanes of batch 120, each in its own test file.
	for _, lane := range []func() map[string]templ.Component{outboundComponents, stockComponents, materialComponents,
		materialFormComponents, movementComponents, invCountComponents, valuationComponents, mrpComponents, sopComponents,
		stockPickComponents} {
		for name, c := range lane() {
			out[name] = c
		}
	}
	// The Controlling lanes of batch 121, each in its own test file.
	for _, lane := range []func() map[string]templ.Component{centerComponents, profitCtrComponents, hierComponents,
		costPlanComponents, coReportComponents, intOrderComponents, settleComponents, allocComponents, scr142Components} {
		for name, c := range lane() {
			out[name] = c
		}
	}
	// The lanes of batch 122 (Finance's assets, leases and revenue,
	// Controlling's analytics), each in its own test file.
	for _, lane := range []func() map[string]templ.Component{fixedAssetComponents, assetPostComponents, deprRunComponents,
		leaseComponents, savedRepComponents, revRecComponents, assetRetComponents, metricComponents, exploreComponents} {
		for name, c := range lane() {
			out[name] = c
		}
	}
	// The Administration lanes of batch 123, each in its own test file.
	for _, lane := range []func() map[string]templ.Component{userComponents, accessRoleComponents, orgUnitComponents,
		agentAdminComponents, connComponents, hookComponents, changeReqComponents, numberingComponents, agentRunComponents,
		recordsComponents} {
		for name, c := range lane() {
			out[name] = c
		}
	}
	// The Administration lanes of batch 135 (wave 2), each in its own
	// test file.
	for _, lane := range []func() map[string]templ.Component{grcControlComponents, riskComponents, oversightComponents} {
		for name, c := range lane() {
			out[name] = c
		}
	}
	// The screens of lane scrclose (PO 2026-12-22), in their own test file.
	for name, c := range scrcloseComponents() {
		out[name] = c
	}
	// The screens of what batches 140 and 141 built (lane scr141).
	for name, c := range scr141Components() {
		out[name] = c
	}
	// Lane scrpur's: Purchasing's remaining operations and the expense pages.
	for name, c := range scrpurComponents() {
		out[name] = c
	}
	// Lane scrpay's: e-invoices, payables and payments screens.
	for name, c := range scrpayComponents() {
		out[name] = c
	}
	// Lane scrfin's: expenses paid in another currency, receipt proposals.
	for name, c := range scrfinComponents() {
		out[name] = c
	}
	// The screens' search (lane shellnav, screens_test.go).
	for name, c := range screensComponents() {
		out[name] = c
	}
	// The screens of collections' and receivables' operations without
	// one (lane scrcoll).
	for name, c := range scrcollComponents() {
		out[name] = c
	}
	// The screens of batch 145's write-downs, credit losses and mass
	// changes (lane scr147).
	maps.Copy(out, scr147Components())
	// The tax number schemes (lane tns, ADR-0088).
	maps.Copy(out, taxSchemeComponents())
	// The bill-to party and payer of sales documents, and a dunning run's
	// letters, e-mails and addresses (lane scrdun).
	maps.Copy(out, orderPartyComponents())
	maps.Copy(out, scrdunComponents())
	return out
}

// paymentComponents are the payment run screens (T73f) and their parts,
// with the variants their branches need.
func paymentComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"Runs":              Runs(signedIn(), runList(true)),
		"runs plain":        runsPage(runList(false)),
		"runs invalid":      runsPage(RunList{Invalid: true}),
		"runs refused":      runsPage(RunList{Refusal: &r}),
		"runs empty":        runsPage(RunList{}),
		"propose plain":     proposeFormView(proposeForm(false)),
		"Run":               Run(signedIn(), runPage(true)),
		"run plain":         runDocument(runPage(false)),
		"run building":      runDocument(RunPage{Number: "PR1", Building: true, Progress: "/payments/1/progress"}),
		"run refused lists": runDocument(RunPage{Number: "PR1", PaymentsError: &r, ExclusionsError: &r}),
		"run empty lists":   runDocument(RunPage{Number: "PR1", Files: "/payments/1/files"}),
		"run own":           runActions(RunPage{Why: i18n.RunOwn}),
		"run form reject":   runFormView(RunForm{Verb: RunReject, ID: "run-reject", Action: "/x", Text: "t", TextError: i18n.ActionReasonNeeded}),
		"run form transmit": runFormView(RunForm{Verb: RunTransmit, ID: "file-1", Action: "/x", File: "f1"}),
		"approval approved": approvalCard(approvalBlock(true)),
		"approval pending":  approvalCard(approvalBlock(false)),
		"payments":          paymentsTable([]PaymentView{paymentView(true), paymentView(false)}, ""),
		"FilesSection":      FilesSection(FilesView{Run: "/payments/1", Files: []BankFileView{fileView(true), fileView(false)}}),
		"files refused":     FilesSection(FilesView{Run: "/payments/1", Error: &r}),
		"files none":        FilesSection(FilesView{Run: "/payments/1"}),
		"FilesLink":         FilesLink("/payments/1/files"),
		"FilesPage":         FilesPage(signedIn(), FilesView{Run: "/payments/1", Files: []BankFileView{fileView(false)}}),
		"ProgressLink":      ProgressLink("/payments/1/progress"),
		"ProgressSection":   ProgressSection(progressView(true)),
		"progress plain":    ProgressSection(progressView(false)),
		"ProgressStatus":    ProgressStatus(progressView(true)),
		"ProgressPoll":      ProgressPoll(progressView(true)),
		"cancel":            cancelFormView(CancelForm{Action: "/x", CSRF: "c", Key: "k", Operation: "o1"}),
		"ProgressPage":      ProgressPage(signedIn(), progressView(true)),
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
		f.Currencies = listedOf(LookupCurrency)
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
	for name, c := range map[string]templ.Component{"amount": optionalMoney(nil), "data": party(""), "code": code("")} {
		if got := markup(t, c); got != `<bdi class="erp-data" translate="no" hx-disable>–</bdi>` {
			t.Errorf("no %s: got %q, want the dash", name, got)
		}
	}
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
			[]string{`role="status"><div class="erp-live" hx-get="/payments/1/progress?part=status&amp;shown=d1" hx-swap="outerHTML" hx-trigger="every 2s"`,
				`<progress`, `max="10"`, `value="4"`, "4 of 10 done", `id="cancel-operation"`}, []string{"resume-button"}},
		"stopped": {progressBody(progressView(false)), []string{`role="status"`, "4 done", `id="resume-button"`, "payments.other"}, []string{"hx-get", "<progress", "cancel-operation"}},
		"lazy": {runDocument(runPage(true)), []string{`<div class="erp-live" hx-get="/payments/1/progress" hx-swap="outerHTML" hx-trigger="load">`, `href="/payments/1/progress"`,
			`<div class="erp-live" hx-get="/payments/1/files" hx-swap="outerHTML" hx-trigger="load">`, `href="/payments/1/files"`, `href="/payments/1?payments_page=p"`,
			`href="/payments/1?exclusions_page=e"`, `href="/approvals/1"`, `119.00<small>EUR</small>`, "sanctions_hit", "2100000001"}, nil},
		"runs": {runsPage(runList(true)), []string{`href="/payments/1"`, "PR100001", `href="/payments?page=t"`, `aria-current="page"`,
			`119.00<small>EUR</small>`, `id="refusal-title"`}, nil},
		"files": {FilesSection(FilesView{Files: []BankFileView{fileView(true), fileView(false)}}), []string{"pain.001.001.03", `id="file-1-button"`, hidden(FieldBankFile, "f1")}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			got := markup(t, tc.c)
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
	if got := markup(t, runDocument(runPage(true))); strings.Count(got, "erp-btn--primary") != 1 {
		t.Errorf("a run's page: got %d primary buttons, want the release alone", strings.Count(got, "erp-btn--primary"))
	}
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
		Source: Label{Key: i18n.InvoiceSourceCapture}, EnteredBy: Name{Text: "Capturer", Agent: true}, Exception: "/approvals/1", Entry: "/journal/entries/1"},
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
		f.InvoiceLists = invoiceLists()
		f.Opened = []map[string]string{{FieldItemQuantity: "1", FieldItemUnit: "EA", FieldItemAmount: "1.00"}}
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
// plain writer, also with nil children) and then into a writer that
// refuses its first, second, … write, so every write's error path in the
// generated code runs and returns the error; and with a cancelled
// context, which every component refuses before writing. A write is
// refused only when the code it is written from passes through a line no
// refusal has passed through yet (writeSitesOf): refusing each of a
// page's writes in turn renders the page once per write, which grows
// with the square of its size, and took a race run of this package past
// twenty minutes with the Finance screens of batch 122.
func TestComponentsRender(t *testing.T) {
	ctx := locale(t)
	size := templruntime.DefaultBufferSize
	// One byte: every write reaches the failing writer at once.
	templruntime.DefaultBufferSize = 1
	t.Cleanup(func() { templruntime.DefaultBufferSize = size })
	covered := lines{}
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
			sites := writeSitesOf(ctx, c)
			for n, site := range sites {
				if covered.all(site) {
					continue
				}
				if err := renderThrough(ctx, c, n); !errors.Is(err, errWrite) {
					t.Fatalf("write %d: got %v, want the write's error", n, err)
				}
				covered.add(site)
			}
			if err := renderThrough(ctx, c, len(sites)); err != nil {
				t.Fatalf("all %d writes accepted: got %v, want the page", len(sites), err)
			}
		})
	}
}

// renderThrough renders c into templ's buffer over a writer that accepts
// n writes and refuses the next.
func renderThrough(ctx context.Context, c templ.Component, n int) error {
	var b templruntime.Buffer
	b.Reset(&failAfter{n: n})
	err := c.Render(ctx, &b)
	if err == nil {
		err = b.Flush()
	}
	return err
}

// lines are source lines, "file:line", as a set.
type lines map[string]bool

// all reports whether every line of site is in the set.
func (l lines) all(site []string) bool {
	for _, line := range site {
		if !l[line] {
			return false
		}
	}
	return true
}

// add puts the site's lines in the set.
func (l lines) add(site []string) {
	for _, line := range site {
		l[line] = true
	}
}

// siteRecorder accepts every write as failAfter does (so it is handed the
// same writes, in the same order) and notes, for each, the lines of the
// package's own code on its stack: the error checks a refusal of that
// write returns through.
type siteRecorder struct{ sites [][]string }

func (r *siteRecorder) note() {
	pcs := make([]uintptr, 128)
	frames := runtime.CallersFrames(pcs[:runtime.Callers(3, pcs)])
	var site []string
	for {
		f, more := frames.Next()
		if strings.Contains(f.File, "/internal/web/ui/") && !strings.HasSuffix(f.File, "_test.go") {
			site = append(site, f.File+":"+strconv.Itoa(f.Line))
		}
		if !more {
			break
		}
	}
	r.sites = append(r.sites, site)
}

func (r *siteRecorder) Write(p []byte) (int, error) {
	r.note()
	return len(p), nil
}

func (r *siteRecorder) WriteString(s string) (int, error) {
	r.note()
	return len(s) - 1, nil
}

// writeSitesOf are the sites of the writes c's rendering makes, in order.
func writeSitesOf(ctx context.Context, c templ.Component) [][]string {
	rec := &siteRecorder{}
	var b templruntime.Buffer
	b.Reset(rec)
	if c.Render(ctx, &b) == nil {
		// A rendering that fails here fails the test's first one too.
		_ = b.Flush()
	}
	return rec.sites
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

// findWith is the first element with tag below n whose attribute key is val.
func findWith(n *html.Node, tag, key, val string) *html.Node {
	if got, _ := attr(n, key); n.Type == html.ElementNode && n.Data == tag && got == val {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if f := findWith(c, tag, key, val); f != nil {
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
	form := findWith(doc, "form", "class", "erp-shell-signout")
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
	if got := link("javascript:alert(1)")["href"]; got != "about:invalid#TemplFailedSanitizationURL" {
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

// TestAmountWithoutLocale: outside a request with a locale an amount is
// the API's.
func TestAmountWithoutLocale(t *testing.T) {
	var out bytes.Buffer
	if err := amount(Money{Amount: "1.00", Currency: "EUR"}).Render(context.Background(), &out); err != nil || out.String() != "1.00 EUR" {
		t.Errorf("got %q, %v", out.String(), err)
	}
}

// TestNavFor: each screen's row joins the navigation of a person who may
// read it, under its module, between home and the service's status, a
// screen still planned (ds.NavRow.Planned) like one built, so a lane that
// builds one changes nothing here; a module without screens is named and
// is no link; before sign-in the public rows alone are shown.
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
		"none":          {"", "/ /health"},
		"approvals":     {"workflow.request.read", "/ /approvals /health"},
		"invoices":      {"payables.invoice.read", "/ /invoices /down-payment-requests /health"},
		"bank":          {"payments.statement.read", "/ /bank /reports /health"},
		"payments":      {"payments.run.read", "/ /payments /health"},
		"close":         {"ledger.period.read", "/ /close /health"},
		"journal":       {"ledger.entry.read", "/ /journal /templates /clearings /reports /health"},
		"audit":         {"audit.event.read", "/ /reports /health"},
		"accounts":      {"ledger.account.read", "/ /accounts /health"},
		"rates":         {"ledger.rate.read", "/ /exchange-rates /health"},
		"suppliers":     {"partner.supplier.read", "/ /suppliers /customers /health"},
		"cash":          {"cash.position.read", "/ /cash /health"},
		"closing":       {"closing.close.read", "/ /closing/calendar /health"},
		"tax":           {"tax.registration.read", "/ /tax /health"},
		"consolidation": {"consolidation.read", "/ /health"},
		"requisitions":  {"procurement.requisition.read", "/ /purchasing/requisitions /health"},
		"orders":        {"procurement.order.read", "/ /purchasing/orders /purchasing/delivery-performance /health"},
		"rfqs":          {"procurement.rfq.read", "/ /purchasing/rfqs /health"},
		"contracts":     {"procurement.contract.read", "/ /purchasing/contracts /health"},
		"receipts":      {"procurement.receipt.read", "/ /purchasing/receipts /health"},
		"spend":         {"analytics.query.run", "/ /analytics /health"},
		"quotations":    {"sales.quotation.read", "/ /quotations /health"},
		"sales orders":  {"sales.order.read", "/ /sales-orders /credit-blocks /health"},
		"prices":        {"sales.price.read", "/ /sales-prices /health"},
		"billing":       {"sales.billing.read", "/ /billing /intercompany-billings /health"},
		"receivables":   {"receivables.invoice.read", "/ /customer-invoices /customer-down-payments /bad-debt-reliefs /receipts /customer-refunds /receipt-proposals /receivables/aging /receivables/statement /credit-losses /health"},
		"collections":   {"collections.worklist.read", "/ /collections /collector-assignments /customer-contacts /promises-to-pay /health"},
		"dunning":       {"collections.dunning.read", "/ /dunning /dunning-blocks /health"},
		"disputes":      {"collections.dispute.read", "/ /disputes /health"},
		"materials":     {"materials.material.read", "/ /materials /material-mass-changes /health"},
		"valuation":     {"inventory.valuation.read", "/ /valuations /write-downs /net-realizable-values /health"},
		"stock":         {"inventory.stock.read", "/ /stock /stock-movements /counts /counts/due /health"},
		"shipping":      {"shipping.delivery.read", "/ /outbound-deliveries /health"},
		"plans":         {"mrp.plan.read", "/ /planning/plans /planning/runs /health"},
		"S&OP":          {"mrp.sop.read", "/ /planning/sop /health"},
		"centers":       {"ledger.cost_center.read", "/ /cost-centers /profit-centers /segments /hierarchies /center-changes /health"},
		"plan versions": {"controlling.plan.read", "/ /plan-categories /plan-lines /plan-comparison /health"},
		"int. orders":   {"controlling.order.read", "/ /internal-orders /health"},
		"allocations":   {"controlling.allocation.read", "/ /allocation-cycles /health"},
		"key figures":   {"controlling.key_figure.read", "/ /key-figures /health"},
		"margin":        {"controlling.margin.read", "/ /health"},
		"profitability": {"controlling.profitability.read", "/ /health"},
		"assets": {"assets.asset.read", "/ /fixed-assets /asset-acquisitions /asset-retirements /asset-transfers" +
			" /depreciation-runs /asset-history-sheet /health"},
		"leases":          {"leases.contract.read", "/ /leases /lease-runs /health"},
		"revenue":         {"revenue.contract.read", "/ /revenue-contracts /revenue-runs /health"},
		"saved reports":   {"analytics.report.read", "/ /saved-reports /report-runs /health"},
		"metric watchers": {"analytics.watcher.read", "/ /metric-watchers /health"},
		"metric alerts":   {"analytics.alert.read", "/ /metric-alerts /health"},
		"process maps":    {"processmining.log.read", "/ /process-maps /health"},
		"access":          {"identity.access.read", "/ /users /roles /sod-rules /health"},
		"organisation":    {"tenancy.org.read", "/ /companies /org-units /health"},
		"config versions": {"config.version.read", "/ /number-ranges /tax-number-schemes /config-versions /health"},
		"change requests": {"config.change.read", "/ /change-requests /regression-suites /country-packs /health"},
		"connectors":      {"integration.connector.read", "/ /connectors /integration-messages /health"},
		"webhooks":        {"integration.webhook.read", "/ /webhooks /health"},
		"agent sessions":  {"agents.session.read", "/ /agent-sessions /recommendations /agent-runs /health"},
		"AI policy":       {"agents.ai_policy.read", "/ /ai-policy /health"},
		"risks":           {"grc.risk.read", "/ /risks /health"},
		"jobs":            {"platform.operation.read", "/ /operations /health"},
		"audit evidence":  {"audit.evidence.export", "/ /audit-exports /health"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := paths(NavFor(func(p string) bool { return p == tc.permission })); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
	// A row whose page needs more than its own read (ds.NavRow.All) joins
	// with each of the rest held too, and not with one missing.
	for name, tc := range map[string]struct {
		held []string
		want string
	}{
		"closing with entries":   {[]string{"closing.close.read", "ledger.entry.read"}, "/ /journal /templates /clearings /closing /accruals /year-end /closing/calendar /reports /health"},
		"centers with entries":   {[]string{"ledger.cost_center.read", "ledger.entry.read"}, "/ /journal /templates /clearings /reports /cost-centers /profit-centers /segments /hierarchies /center-changes /center-balances /health"},
		"profitability, billing": {[]string{"controlling.profitability.read", "sales.billing.read"}, "/ /billing /intercompany-billings /profitability /health"},
		"spend with its reads": {append([]string{"analytics.query.run"}, spendReads...), "/ /accounts /companies /suppliers /invoices /down-payment-requests /purchasing/orders /purchasing/contracts" +
			" /purchasing/spend /purchasing/delivery-performance /customers /cost-centers /profit-centers /segments /hierarchies /center-changes /analytics /org-units /health"},
		"spend, one read short": {append([]string{"analytics.query.run"}, spendReads[1:]...), "/ /accounts /suppliers /invoices /down-payment-requests /purchasing/orders /purchasing/contracts" +
			" /purchasing/delivery-performance /customers /cost-centers /profit-centers /segments /hierarchies /center-changes /analytics /health"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := paths(NavFor(func(p string) bool { return slices.Contains(tc.held, p) })); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
	const all = "/ /approvals /journal /templates /clearings /accounts /exchange-rates /companies /suppliers /invoices /down-payment-requests /expense-reports /my-expense-reports /e-invoices /outgoing-e-invoices /e-invoice-deadlines /payments /bank /cash" +
		" /close /closing /accruals /year-end /closing/calendar" +
		" /fixed-assets /asset-acquisitions /asset-clearing-items /asset-retirements /asset-transfers /depreciation-runs /asset-history-sheet" +
		" /leases /lease-runs /revenue-contracts /revenue-runs /tax /consolidation /reports" +
		" /purchasing/requisitions /purchasing/orders /purchasing/rfqs /purchasing/contracts /purchasing/catalog /purchasing/receipts /purchasing/stock-transport-orders /purchasing/spend" +
		" /purchasing/delivery-performance" +
		" /customers /quotations /sales-orders /credit-blocks /sales-prices /billing /intercompany-billings /customer-invoices" +
		" /customer-down-payments /bad-debt-reliefs /returns-orders /credit-memo-requests /receipts /customer-refunds /receipt-proposals /receivables/aging" +
		" /receivables/statement /credit-losses /collections /collector-assignments /customer-contacts /promises-to-pay /dunning /dunning-blocks /disputes" +
		" /materials /material-mass-changes /valuations /write-downs /net-realizable-values /stock /stock-movements /outbound-deliveries /counts /counts/due /planning/plans /planning/runs /planning/sop" +
		" /cost-centers /profit-centers /segments /hierarchies /center-changes /plan-categories /plan-lines /internal-orders /settlement-runs" +
		" /allocation-cycles /allocation-runs /key-figures /plan-actual /plan-comparison /center-balances /margin-report /profitability" +
		" /segment-margin /margin-levels /saved-reports /report-runs /metric-watchers /metric-alerts /analytics /process-maps" +
		" /users /roles /sod-rules /org-units /number-ranges /tax-number-schemes /change-requests /regression-suites /config-versions /country-packs" +
		" /connectors /integration-messages /webhooks /agent-sessions /recommendations /agent-runs /ai-policy" +
		" /risks /controls /control-matrix /retention /legal-holds /archiving-runs /operations /audit-exports /health"
	if got := paths(NavFor(func(string) bool { return true })); got != all {
		t.Errorf("every permission: got %q, want %q", got, all)
	}
	if got := paths(Shell{}.shell(true).Nav); got != "/ /health" {
		t.Errorf("before sign-in: got %q, want the public rows", got)
	}
	seen := map[string]bool{}
	for _, row := range Navigation {
		if !ds.HasIcon(row.Icon) {
			t.Errorf("%s: icon %q is not in the design system's set", row.Path, row.Icon)
		}
		if row.Path == "" && (row.Label != row.Module || len(row.Any) > 0 || row.Public || row.Planned) {
			t.Errorf("%s: a module without screens is its name alone", row.Label)
		}
		if row.Path != "" && seen[row.Path] {
			t.Errorf("%s: listed twice", row.Path)
		}
		seen[row.Path] = true
	}
}

// TestNavPlanned: a person who may read everything is shown every row, a
// screen still planned by its name and never as a link, in the side
// navigation and on the home page, and every other screen as a link.
func TestNavPlanned(t *testing.T) {
	s := shell()
	s.Person = &Person{CSRF: "token-1"}
	s.Nav = NavFor(func(string) bool { return true })
	var out bytes.Buffer
	if err := Home(s, HomePage{}).Render(locale(t), &out); err != nil {
		t.Fatal(err)
	}
	for _, row := range Navigation {
		if row.Path == "" {
			continue
		}
		page := out.String()
		if row.Under != "" {
			// A pruned screen is linked from its area's page instead.
			area := s
			area.Current = row.Under
			var b bytes.Buffer
			if err := Screen(area, Value("c")).Render(locale(t), &b); err != nil {
				t.Fatal(err)
			}
			page = b.String()
		}
		if got := strings.Contains(page, `href="`+row.Path+`"`); got == row.Planned {
			t.Errorf("%s: planned %v, linked %v, want a link exactly to a screen that is built", row.Path, row.Planned, got)
		}
	}
}
