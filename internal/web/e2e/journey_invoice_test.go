package e2e

import (
	"context"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/agent"
	"github.com/mustie7iy/agentic-erp/internal/apitools"
	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/capture"
	"github.com/mustie7iy/agentic-erp/internal/llm/llmtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/authn/authntest"
	"github.com/mustie7iy/agentic-erp/internal/platform/blobstore/blobstoretest"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// The first agent journey (po:2026-12-25; docs/demo-script.md, Journey 1),
// played whole: a supplier's document captured, matched to its order and
// receipt and held, looked at by the exceptions agent, decided by people.

// advice is what the test's model recommends: the journey shows it as the
// agent wrote it and no page depends on its words.
const advice = "The order agreed 12.00 a ream and the invoice charges 13.00; all ten were received."

// newInvoiceJourney is a tenant whose PO-1 (10 reams at 12.00) is received
// and whose supplier's document charges 13.00.
func newInvoiceJourney(t *testing.T) (stack, fixture.Env) {
	t.Helper()
	f := fixture.New(t, append([]string{"tenancy.org.read", "platform.operation.read", "agents.session.record"}, fixture.InvoicePermissions...)...)
	f.Tenant.AllCompanies(t, f.Tenant.Agent)
	f.Receive(t, f.Order(t, f.Supplier, "PO-1"), 1, "10", "GR-1")
	s3 := blobstoretest.New(t)
	e := &capture.Extraction{DocumentKind: "invoice", VendorName: "Supplier", InvoiceNumber: "JOURNEY-1", InvoiceDate: "2026-03-10", PurchaseOrder: "PO-1",
		Currency: "EUR", Lines: []capture.Line{{Description: "Paper", Quantity: "10", Amount: "130.00", POLine: 1, TaxRate: "19"}}, TaxAmount: "24.70",
		GrossAmount: "154.70", Confidence: "high"}
	return stackWith(t, f.Tenant, f.Tenant.Human, func(cfg *app.Config) { cfg.Objects, cfg.Extractor = s3.Store(), reads{e: e} }), f
}

// TestInvoiceJourneyInTheBrowser: the clerk captures the supplier's
// document, matches the invoice, which is held on its price, and finds the
// agent's recommendation on it, which changed nothing; the approver lets
// the exception through in the inbox; the clerk posts the invoice and
// records what they did with the recommendation. Every state passes axe.
func TestInvoiceJourneyInTheBrowser(t *testing.T) {
	browserCtx := browse(t)
	s, f := newInvoiceJourney(t)
	src := axe(t)
	signIn(t, browserCtx, s)
	clerk, c := tab(t, browserCtx, "", 1280)
	invoice := captureAndMatch(t, clerk, s, f)
	audit(t, clerk, src, "en", "ltr", 1280)

	investigate(t, s, f)
	page := invoicePath(invoice)
	if err := chromedp.Do(clerk, chromedp.Navigate(s.url+page), settled); err != nil {
		t.Fatal(err)
	}
	waitFor(t, clerk, page, advice)
	if status := invoiceStatus(t, invoice); status != "on_hold" {
		t.Errorf("the invoice after the agent: got %s, want on_hold: the agent only recommends", status)
	}
	audit(t, clerk, src, "en", "ltr", 1280)
	shot(t, clerk, "journey-invoice-recommended")

	approver := browse(t)
	s.signInAs(f.Approver)
	signIn(t, approver, s)
	letThrough(t, approver, s, src)

	postAndRecord(t, clerk, s, page)
	audit(t, clerk, src, "en", "ltr", 1280)
	if status := invoiceStatus(t, invoice); status != "posted" {
		t.Errorf("the invoice at the journey's end: got %s, want posted", status)
	}
	for _, e := range c.errors() {
		t.Errorf("browser: %s", e)
	}
}

// captureAndMatch is the clerk's first half: from the invoices' list to
// the capture, the document uploaded, and the captured invoice matched and
// held.
func captureAndMatch(t *testing.T, ctx context.Context, s stack, f fixture.Env) uuid.UUID {
	t.Helper()
	file := filepath.Join(t.TempDir(), "invoice.pdf")
	if err := os.WriteFile(file, []byte("%PDF-1.7\n% the supplier's invoice JOURNEY-1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := chromedp.Do(ctx,
		chromedp.Navigate(s.url+"/invoices"),
		chromedp.WaitVisible(chromedp.CSS(`main a[href="/invoices/capture"]`)),
		chromedp.Click(chromedp.CSS(`main a[href="/invoices/capture"]`)),
		chromedp.WaitVisible(chromedp.CSS("#upload-file")),
		chromedp.SetValue(chromedp.CSS("#capture-company"), f.DE.String()),
		chromedp.SetUploadFiles(chromedp.CSS("#upload-file"), []string{file}),
		chromedp.Click(chromedp.CSS(`main form[action="/invoices/capture"] button[type=submit]`)),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, ctx, "/invoices/0", "JOURNEY-1")
	var id uuid.UUID
	pgtest.Scan(t, `SELECT id FROM payables.supplier_invoice WHERE tenant_id = $1 AND supplier_reference = 'JOURNEY-1'`, []any{f.Tenant.ID}, &id)
	if err := chromedp.Do(ctx, settled, chromedp.Click(chromedp.CSS(`form[action$="/match"] button`))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, ctx, invoicePath(id), "Three-way match: 1 issue(s)")
	return id
}

// investigate runs the exceptions agent as an operator does (erp agent
// invoices), through the stack's API with its own pass, on a scripted
// model.
func investigate(t *testing.T, s stack, f fixture.Env) {
	t.Helper()
	srv := httptest.NewServer(s.api.Handler)
	t.Cleanup(srv.Close)
	session, invoice := regexp.MustCompile(`session id is ([0-9a-f-]{36})`), regexp.MustCompile(`Invoice ([0-9a-f-]{36})`)
	model := llmtest.New(t,
		llmtest.ToolFn("getSupplierInvoice", func(body string) any { return map[string]any{"id": invoice.FindStringSubmatch(body)[1]} }),
		llmtest.ToolFn("listMatchResults", func(body string) any { return map[string]any{"id": invoice.FindStringSubmatch(body)[1]} }),
		llmtest.ToolFn("createRecommendation", func(body string) any {
			return map[string]any{"body": map[string]any{"session_id": session.FindStringSubmatch(body)[1], "object_type": agent.ObjectType,
				"object_id": invoice.FindStringSubmatch(body)[1], "kind": "approve_with_variance", "content": advice}}
		}),
		llmtest.Final("A person decides."))
	a := agent.Agent{LLM: model.Runner(), API: &apitools.Client{BaseURL: srv.URL,
		Token: s.is.TokenFor(t, authntest.User{Tenant: f.Tenant.ID, Subject: f.Tenant.Agent.Subject}, uuid.NewString())}}
	res, err := a.Review(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if res.Recommendations != 1 {
		t.Fatalf("the agent's review: got %+v, want one recommendation", res)
	}
}

// letThrough is the approver's job: the exception's request opened from
// the inbox and approved with a comment.
func letThrough(t *testing.T, browserCtx context.Context, s stack, src string) {
	t.Helper()
	ctx, c := tab(t, browserCtx, "", 1280)
	link := `main a[href^="/approvals/0"]`
	if err := chromedp.Do(ctx,
		chromedp.Navigate(s.url+"/approvals"),
		chromedp.WaitVisible(chromedp.CSS(link)),
		chromedp.Click(chromedp.CSS(link)),
		chromedp.WaitVisible(chromedp.CSS("#approve-comment")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, ctx, "/approvals/", "JOURNEY-1")
	audit(t, ctx, src, "en", "ltr", 1280)
	if err := chromedp.Do(ctx,
		chromedp.SendKeys(chromedp.CSS("#approve-comment"), "The new price list was agreed"),
		chromedp.Click(chromedp.CSS(`form[action$="/approve"] button`)),
	); err != nil {
		t.Fatal(err)
	}
	waitFor(t, ctx, "/approvals?done=approved", "You approved the request.")
	for _, e := range c.errors() {
		t.Errorf("the approver's browser: %s", e)
	}
}

// postAndRecord is the clerk's second half: the invoice, let through,
// posted, its journal entry opened from its page, and the recommendation
// recorded as followed.
func postAndRecord(t *testing.T, ctx context.Context, s stack, page string) {
	t.Helper()
	post := `form[action$="/post"] button`
	if err := chromedp.Do(ctx,
		chromedp.Navigate(s.url+page), settled,
		chromedp.Click(chromedp.CSS(fmt.Sprintf(`details:has(%s) > summary`, strings.TrimSuffix(post, " button")))),
		chromedp.Click(chromedp.CSS(post)),
	); err != nil {
		t.Fatal(err)
	}
	waitFor(t, ctx, page+"?done=posted", "The invoice is posted.")
	if err := chromedp.Do(ctx, settled, chromedp.Click(chromedp.CSS(`main a[href^="/journal/entries/"]`))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, ctx, "/journal/entries/", "130.00")
	if err := chromedp.Do(ctx, chromedp.Navigate(s.url+page)); err != nil {
		t.Fatal(err)
	}
	waitFor(t, ctx, page, advice)
	if err := chromedp.Do(ctx, settled,
		chromedp.Focus(chromedp.CSS(`form[action$="/decide"] input[type=radio]`)),
		chromedp.KeyEvent(" "),
		chromedp.Click(chromedp.CSS(`form[action$="/decide"] button`)),
	); err != nil {
		t.Fatal(err)
	}
	waitFor(t, ctx, page+"?done=decided", "Your decision on the recommendation is recorded.")
}

func invoiceStatus(t *testing.T, id uuid.UUID) string {
	t.Helper()
	var status string
	pgtest.Scan(t, `SELECT status FROM payables.supplier_invoice WHERE id = $1`, []any{id}, &status)
	return status
}
