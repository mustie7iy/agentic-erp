package e2e

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// More of lane scrpay's round trips (PO 2026-12-22): an expense report
// entered and posted, a bank file's report from the bank, a statement's
// gap accepted and an intercompany billing entered as a supplier invoice.

// expenseTypes gives company 2000 its one expense type, travel, and its
// expense approval tiers (ADR-0074 As built V111b): a report its employee
// submits up to 100.00 is approved at once, a larger one by the
// controller.
func expenseTypes(c *config.Config) {
	c.Company("2000").ExpenseTypes = []config.ExpenseType{{Code: "TRAVEL", Name: "Travel", Account: "520000"}}
	c.Company("2000").ExpenseApprovalTiers = []config.ApprovalTier{{UpTo: "100.00"}, {Steps: []config.ApprovalStep{{Role: "controller", Approvals: 1}}}}
}

// TestRoundTripsOfExpenseReports: a report entered for an employee
// (refused first for an amount that is no number) and posted on a date
// (refused first for a date that is none); then the employee's own
// reports, submitted through the API (ADR-0074 As built V111a/b): one its
// tier approved at once is posted from its page as an entered one, one
// waiting for the controller says so, links its request and offers no
// posting.
func TestRoundTripsOfExpenseReports(t *testing.T) {
	endToEnd(t)
	f := fixture.NewWith(t, nil, expenseTypes, append([]string{"tenancy.org.read", "payables.expense.read", "payables.expense.write",
		"payables.expense.post", "payables.expense.submit", "payables.expense.employee.assign", "partner.supplier.read"}, fixture.InvoicePermissions...)...)
	s := stackFor(t, f.Tenant, f.Approver)
	v := visiting(t, s)
	ours := func(t *testing.T, text string) map[string]any {
		t.Helper()
		for _, r := range apiItems(t, s, f.Tenant.Human, "/v1/expense-reports?page_size=100") {
			if r["description"] == text {
				return r
			}
		}
		return nil
	}
	heldOf := func(text string) func(t *testing.T) string {
		return func(t *testing.T) string {
			t.Helper()
			r := ours(t, text)
			if r == nil {
				return "none"
			}
			return fmt.Sprintf("%v %v %v", r["status"], r["gross_amount"], r["posting_date"])
		}
	}
	held := heldOf("Trade fair, Cologne")
	roundTrip(t, v, trip{route: "POST /expense-reports/new", page: ui.NewExpensePath, form: "expense",
		wrong: map[string]string{ui.FieldCompany: f.DE.String(), ui.FieldExpEmployee: "BP90000001", ui.FieldExpCurrency: "EUR",
			ui.FieldExpText: "Trade fair, Cologne", ui.FieldExpLineDate: "2026-03-10", ui.FieldExpLineType: "TRAVEL", ui.FieldExpLineAmount: "lots",
			ui.FieldExpLineTax: "V1"},
		field: ui.FieldExpLineAmount, right: map[string]string{ui.FieldExpLineAmount: "119.00"},
		read: held, want: "entered map[amount:119.00 currency:EUR] <nil>",
		done: "The expense report is entered", shown: []string{"Trade fair, Cologne", "TRAVEL Travel", "119.00"},
		list: ui.ExpensesPath + "?status=entered", listed: []string{"BP90000001", "119.00"}})
	page := ui.ExpensePath(fmt.Sprint(ours(t, "Trade fair, Cologne")["id"]))
	roundTrip(t, v, trip{route: "POST /expense-reports/{id}/post", page: page, form: "expense-post",
		wrong: map[string]string{ui.FieldPostingDate: "31.03.2026"}, field: ui.FieldPostingDate, right: map[string]string{ui.FieldPostingDate: "2026-03-31"},
		read: held, want: "posted map[amount:119.00 currency:EUR] 2026-03-31",
		done: "The expense report is posted", shown: []string{"2026-03-31"},
		list: ui.ExpensesPath + "?status=posted", listed: []string{"119.00"}})
	submittedReports(t, s, f, v, heldOf)
}

// submittedReports are the employee's own reports: Tenant.Human is named
// the employee BP90000001 and submits two through the API; the approver,
// signed in, posts the one approved at once and finds the other waiting.
func submittedReports(t *testing.T, s stack, f fixture.Env, v *visitor, heldOf func(string) func(*testing.T) string) {
	t.Helper()
	apiSend(t, s, f.Tenant.Human, 201, "/v1/expense-employees",
		fmt.Sprintf(`{"legal_entity_id":%q,"principal_id":%q,"employee_id":%q}`, f.DE, f.Tenant.Human.ID, f.Supplier), "")
	submit := func(text, amount string) string {
		r := apiSend(t, s, f.Tenant.Human, 201, "/v1/me/expense-reports", fmt.Sprintf(`{"legal_entity_id":%q,"description":%q,"lines":[`+
			`{"expense_date":"2026-03-10","expense_type":"TRAVEL","amount":{"amount":%q,"currency":"EUR"}}]}`, f.DE, text, amount), "")
		return fmt.Sprint(r["id"])
	}
	approved, waiting := submit("Taxi to the fair", "80.00"), submit("Flight to the fair", "450.00")
	page := ui.ExpensePath(waiting)
	r := v.get(page)
	for _, want := range []string{"Waiting for approval", "Submitted by the employee", `href="` + ui.ApprovalsPath + "/"} {
		if !strings.Contains(r.body, want) {
			t.Errorf("the report waiting: got no %q", want)
		}
	}
	if strings.Contains(r.body, `action="`+page+"/"+ui.ExpensePost+`"`) {
		t.Error("the report waiting: got its posting offered, want none until it is approved")
	}
	roundTrip(t, v, trip{route: "POST /expense-reports/{id}/post", page: ui.ExpensePath(approved), form: "expense-post",
		wrong: map[string]string{ui.FieldPostingDate: "31.03.2026"}, field: ui.FieldPostingDate, right: map[string]string{ui.FieldPostingDate: "2026-03-31"},
		read: heldOf("Taxi to the fair"), want: "posted map[amount:80.00 currency:EUR] 2026-03-31",
		done: "The expense report is posted", shown: []string{"Submitted by the employee"},
		list: ui.ExpensesPath + "?status=posted", listed: []string{"80.00"}})
}

// TestRoundTripsOfABankFile: a released run's file sent to the bank and
// the bank's report on it recorded (refused first for a reference longer
// than the screen takes).
func TestRoundTripsOfABankFile(t *testing.T) {
	endToEnd(t)
	s := newRuns(t, "")
	files := apiItems(t, s.stack, s.f.Tenant.Human, "/v1/bank-files?payment_run_id="+s.released.String())
	if len(files) != 1 {
		t.Fatalf("the released run's bank files: got %d, want 1", len(files))
	}
	file := fmt.Sprint(files[0]["id"])
	tag := versionOf(t, s.stack, s.f.Approver, "/v1/bank-files/"+file)
	apiSend(t, s.stack, s.f.Approver, http.StatusAccepted, "/v1/bank-files/"+file+":transmit", "", tag)
	if n := fixture.RunTransmissions(t, s.objects); n < 1 {
		t.Fatalf("the transmitter sent %d files, want the run's", n)
	}
	v := visiting(t, s.stack)
	status := func(t *testing.T) string {
		t.Helper()
		return apiFields(t, s.stack, s.f.Tenant.Human, "/v1/bank-files/"+file, "status")
	}
	run := runPage(s.released)
	roundTrip(t, v, trip{route: "POST /payments/{id}/files/{file}/report", page: run + "/files", form: "report-" + file,
		wrong: map[string]string{ui.FieldFileOutcome: ui.FileOutcomeAccept, ui.FieldFileRef: strings.Repeat("R", 201)}, field: ui.FieldFileRef,
		right: map[string]string{ui.FieldFileRef: "PAIN002-4711"},
		read:  status, want: "status=acknowledged", done: "The bank's report on the file is recorded.",
		detail: run + "/files", shown: []string{"Accepted by the bank"},
		list: "/payments?status=released", listed: []string{strings.TrimPrefix(apiFields(t, s.stack, s.f.Tenant.Human, "/v1/payment-runs/"+s.released.String(),
			"document_number"), "document_number=")}})
}

// TestRoundTripsOfAStatementGap: the statement after a missing one has
// its gap accepted with a reason (refused first without one).
func TestRoundTripsOfAStatementGap(t *testing.T) {
	endToEnd(t)
	b := newBank(t, true)
	b.f.Tenant.Grant(t, "payments.statement.gap.accept", b.f.Approver)
	var gap string
	for _, st := range apiItems(t, b.stack, b.f.Tenant.Human, "/v1/bank-statements?page_size=100") {
		if st["status"] == "gap" {
			gap = fmt.Sprint(st["id"])
		}
	}
	if gap == "" {
		t.Fatal("no statement in gap")
	}
	v := visiting(t, b.stack)
	accepted := func(t *testing.T) string {
		t.Helper()
		return apiFields(t, b.stack, b.f.Tenant.Human, "/v1/bank-statements/"+gap, "gap_reason")
	}
	roundTrip(t, v, trip{route: "POST /bank/statements/{id}/accept-gap", page: statementPage(uuid.MustParse(gap)), form: "statement-accept-gap",
		wrong: map[string]string{ui.FieldComment: ""}, field: ui.FieldComment, right: map[string]string{ui.FieldComment: "The bank skipped statement 2"},
		read: accepted, want: "gap_reason=The bank skipped statement 2", done: "The gap is accepted.",
		shown: []string{"The bank skipped statement 2"}, list: ui.BankPath, listed: []string{"S3"}})
}

// icBilling inserts company 1000's posted billing to company 2000 of a
// released order of 2000's from the business partner that is 1000, as
// sales keeps it once billed (the billing's own scene is sales' tests'),
// and returns it.
func icBilling(t *testing.T, f fixture.Env) uuid.UUID {
	t.Helper()
	sister := f.NewSupplier(t, "IC-1000")
	pgtest.Exec(t, `UPDATE partner.business_partner SET group_company_id = $2, version = version + 1 WHERE id = $1`, sister, f.US)
	order := f.Order(t, sister, "PO-IC-1")
	id := uuid.Must(uuid.NewV7())
	pgtest.Exec(t, `INSERT INTO sales.intercompany_billing (tenant_id, id, document_number, legal_entity_id, customer_id, purchase_order_id,
		purchase_order_number, receiving_legal_entity_id, issue_document_id, issue_document_number, billing_date, posting_date, currency, net_amount,
		tax_amount, customer_invoice_id, customer_invoice_number, journal_entry_year, journal_entry_id, created_by)
		VALUES ($1, $2, 'BD-IC-1', $3, gen_random_uuid(), $4, 'PO-IC-1', $5, gen_random_uuid(), 'MD-1', '2026-03-12', '2026-03-12', 'EUR', 12000, 0,
		gen_random_uuid(), 'CI-IC-1', 2026, gen_random_uuid(), $6)`, f.Tenant.ID, id, f.US, order, f.DE, f.Tenant.Human.ID)
	pgtest.Exec(t, `INSERT INTO sales.intercompany_billing_item (tenant_id, billing_id, item_no, po_item_no, material_id, description, quantity, uom_code,
		unit_price, price_unit, net_amount, account_id, tax_amount) VALUES ($1, $2, 1, 1, gen_random_uuid(), 'Paper', 10, 'EA', 1200, 1, 12000,
		gen_random_uuid(), 0)`, f.Tenant.ID, id)
	return id
}

// TestRoundTripsOfAnIntercompanyBilling: company 1000's billing to company
// 2000 entered as 2000's supplier invoice from the payables' list of
// billings (a button).
func TestRoundTripsOfAnIntercompanyBilling(t *testing.T) {
	endToEnd(t)
	f := fixture.New(t, append([]string{"tenancy.org.read", "sales.billing.read"}, fixture.InvoicePermissions...)...)
	billing := icBilling(t, f)
	s := stackFor(t, f.Tenant, f.Approver)
	v := visiting(t, s)
	entered := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, inv := range apiItems(t, s, f.Tenant.Human, "/v1/supplier-invoices?page_size=100") {
			if inv["intercompany_billing_id"] == billing.String() {
				out = append(out, fmt.Sprintf("%v %v %v", inv["source"], inv["supplier_reference"], inv["gross_amount"]))
			}
		}
		return strings.Join(out, ",")
	}
	roundTrip(t, v, trip{route: "POST /intercompany-billings/{id}/enter", page: ui.ICBillingsPath + "?legal_entity_id=" + f.DE.String(),
		form: "icbilling-" + billing.String(),
		read: entered, want: "edi BD-IC-1 map[amount:120.00 currency:EUR]",
		done: "The billing is entered as the receiving company's supplier invoice.", shown: []string{"BD-IC-1", "120.00"},
		list: "/invoices", listed: []string{"BD-IC-1"}})
}

// TestTreasuryEntriesInTheBrowser: the expense reports' list and form, a
// run's files with the bank's report and a statement in gap with its
// acceptance, in English, French and right to left at a desktop's and a
// phone's width, with every check of TestPagesInTheBrowser and axe at
// zero.
func TestTreasuryEntriesInTheBrowser(t *testing.T) {
	b := newBank(t, true)
	b.f.Tenant.Grant(t, "payments.statement.gap.accept", b.f.Approver)
	b.f.Tenant.Grant(t, "payables.expense.read", b.f.Approver)
	b.f.Tenant.Grant(t, "payables.expense.write", b.f.Approver)
	var gap uuid.UUID
	for _, st := range apiItems(t, b.stack, b.f.Tenant.Human, "/v1/bank-statements?page_size=100") {
		if st["status"] == "gap" {
			gap = uuid.MustParse(fmt.Sprint(st["id"]))
		}
	}
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, b.stack)
	paths := []string{statementPage(gap), ui.ExpensesPath, ui.NewExpensePath}
	for _, l := range []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}} {
		for _, width := range []int64{1280, 390} {
			for _, path := range paths {
				t.Run(fmt.Sprintf("%s %d %s", l.lang, width, path), func(t *testing.T) {
					checkPage(t, browserCtx, b.stack, src, l.header, l.lang, l.dir, width, path)
				})
			}
		}
	}
}
