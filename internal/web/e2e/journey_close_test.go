package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"regexp"
	"testing"

	"github.com/chromedp/chromedp"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/apitools"
	"github.com/mustie7iy/agentic-erp/internal/closeagent"
	"github.com/mustie7iy/agentic-erp/internal/llm/llmtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/authn/authntest"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Agent journey 4 (docs/demo-script.md, Journey 4; ADR-0058 §8, §10, §12),
// played whole: the close agent explains a variance by the entry that
// makes it and proposes the accruals of two suppliers that have not
// invoiced yet, as erp agent close-variances and close-accruals run it; a
// person follows each proposal to what it rests on and decides it.

// What the test's model writes: the journey shows it as the agent wrote it
// and no page depends on its words.
const (
	varianceSaid = "One invoice, for new office furniture, makes the whole figure."
	accrualSaid  = "Two monthly invoices came and this month's has not."
)

// closeJourney is the cockpit's March close (no proposal made yet) of a
// company whose suppliers Storage and Cleaning invoiced 20.00 for each of
// the two months before (the company's first fiscal year is 2026) and not
// for March, and whose office supplies
// hold one invoice of 900.00, above the variance threshold of 100.00.
type closeJourney struct {
	stack
	f                 fixture.Env
	march             uuid.UUID
	storage, cleaning uuid.UUID
}

func newCloseJourney(t *testing.T) closeJourney {
	t.Helper()
	f := fixture.NewWith(t, nil, fixture.CloseCockpit, "tenancy.org.read", "closing.close.read", "closing.close.manage", "closing.accrual.decide",
		"closing.accrual.propose", "closing.variance.propose", "closing.variance.comment", "ledger.entry.read", "ledger.entry.park", "ledger.entry.post",
		"ledger.account.read", "agents.session.read", "agents.session.record", "payables.invoice.read", "payables.invoice.capture", "payables.invoice.post",
		"partner.supplier.read")
	f.Tenant.AllCompanies(t, f.Tenant.Agent)
	j := closeJourney{f: f, storage: f.NewSupplier(t, "STORAGE"), cleaning: f.NewSupplier(t, "CLEANING")}
	for _, month := range []string{"2026-01", "2026-02"} {
		j.invoice(t, j.storage, "STORAGE-"+month, month+"-28", "530000", "20.00", "3.80", "23.80")
		j.invoice(t, j.cleaning, "CLEANING-"+month, month+"-28", "540000", "20.00", "3.80", "23.80")
	}
	j.invoice(t, f.Supplier, "FURNITURE-1", "2026-03-12", "520000", "900.00", "171.00", "1071.00")
	j.march, _ = f.PeriodClose(t, f.DE, 2026, 3)
	j.stack = stackWith(t, f.Tenant, f.Person(t, "controller"), nil)
	return j
}

// invoice posts, in March, the supplier's invoice of the day on the account.
func (j closeJourney) invoice(t *testing.T, supplier uuid.UUID, ref, day, account, net, tax, gross string) {
	t.Helper()
	made, tag := j.f.Must(201, "POST", "/v1/supplier-invoices", fmt.Sprintf(`{"legal_entity_id": %q, "supplier_id": %q, "supplier_reference": %q,
		"invoice_date": %q, "tax_date": "2026-03-12", "posting_date": "2026-03-12", "gross_amount": {"amount": %q, "currency": "EUR"}, "tax_amount": {"amount": %q, "currency": "EUR"},
		"items": [{"account_id": %q, "description": %q, "quantity": {"value": "1", "unit": "EA"}, "amount": {"amount": %q, "currency": "EUR"}, "tax_code": "V1"}]}`,
		j.f.DE, supplier, ref, day, gross, tax, j.f.Account(t, "2000", account), ref, net), "")
	j.f.Must(200, "POST", fmt.Sprintf("/v1/supplier-invoices/%v:post", made["id"]), `{"posting_date": "2026-03-12"}`, tag)
}

// agent is the close agent on the stack's API with its own pass, its model
// answering with the steps.
func (j closeJourney) agent(t *testing.T, steps ...llmtest.Step) *closeagent.Agent {
	t.Helper()
	srv := httptest.NewServer(j.api.Handler)
	t.Cleanup(srv.Close)
	token := j.is.TokenFor(t, authntest.User{Tenant: j.f.Tenant.ID, Subject: j.f.Tenant.Agent.Subject}, uuid.NewString())
	return &closeagent.Agent{LLM: llmtest.New(t, steps...).Runner(), API: &apitools.Client{BaseURL: srv.URL, Token: token}}
}

var journeySession = regexp.MustCompile(`session id is ([0-9a-f-]{36})`)

// lastRead are the items the agent's last tool call read.
func lastRead(t *testing.T, conversation string) []map[string]any {
	t.Helper()
	var read struct {
		Body struct{ Items []map[string]any }
	}
	result := llmtest.LastToolResult(conversation)
	if err := json.Unmarshal([]byte(result), &read); err != nil {
		t.Errorf("what the agent read: %v in %s", err, result)
	}
	return read.Body.Items
}

// explain runs the agent on the close's variances: its model reads the
// rows no one has explained and the entries behind the one there is, and
// proposes a comment citing them. It returns the comment's id.
func (j closeJourney) explain(t *testing.T) string {
	t.Helper()
	account := j.f.Account(t, "2000", "520000").String()
	a := j.agent(t,
		llmtest.Tool("listPeriodCloseVariances", map[string]any{"id": j.march, "basis": "prior_period", "requires_comment": true, "unexplained": true}),
		llmtest.ToolFn("listJournalEntries", func(conversation string) any {
			rows := lastRead(t, conversation)
			if len(rows) != 1 || rows[0]["account_id"] != account {
				t.Errorf("rows to explain: got %v, want the office supplies alone", rows)
			}
			return map[string]any{"legal_entity_id": j.f.DE, "fiscal_year": 2026, "fiscal_period": 3, "account_id": account}
		}),
		llmtest.ToolFn("proposeVarianceComment", func(conversation string) any {
			var cited []any
			for _, entry := range lastRead(t, conversation) {
				cited = append(cited, entry["id"])
			}
			return map[string]any{"body": map[string]any{"session_id": journeySession.FindStringSubmatch(conversation)[1], "close_id": j.march,
				"basis": "prior_period", "account_id": account, "text": varianceSaid, "citations": cited}}
		}),
		llmtest.Final("A person decides."))
	res, err := a.Variances(t.Context(), j.march.String(), "")
	if err != nil || len(res.Proposals) != 1 {
		t.Fatalf("the variances run: got %+v (%v), want one comment proposed", res, err)
	}
	return res.Proposals[0].ID
}

// accrue runs the agent on the close's accruals: its model reads the
// invoices and proposes, for each of the two monthly suppliers, last
// month's amount citing both invoices. It returns the two proposals' ids,
// Storage's first.
func (j closeJourney) accrue(t *testing.T) (string, string) {
	t.Helper()
	propose := func(supplier uuid.UUID, number, what string) llmtest.Step {
		return llmtest.ToolFn("proposeAccrual", func(conversation string) any {
			return map[string]any{"body": map[string]any{"session_id": journeySession.FindStringSubmatch(conversation)[1], "close_id": j.march,
				"account_id": j.f.Account(t, "2000", number), "supplier_id": supplier, "amount": map[string]any{"amount": "20.00", "currency": "EUR"},
				"description": what, "reason": accrualSaid, "evidence": j.monthly(t, supplier)}}
		})
	}
	a := j.agent(t,
		llmtest.Tool("listSupplierInvoices", map[string]any{"legal_entity_id": j.f.DE, "invoice_date_from": "2026-01-01", "invoice_date_to": "2026-03-31"}),
		propose(j.storage, "530000", "Storage of March"), propose(j.cleaning, "540000", "Cleaning of March"),
		llmtest.Final("A person decides."))
	res, err := a.Accruals(t.Context(), j.march.String())
	if err != nil || len(res.Proposals) != 2 {
		t.Fatalf("the accruals run: got %+v (%v), want two proposals", res, err)
	}
	return res.Proposals[0].ID, res.Proposals[1].ID
}

// monthly are the supplier's invoices as a proposal's evidence.
func (j closeJourney) monthly(t *testing.T, supplier uuid.UUID) []any {
	t.Helper()
	var evidence []any
	for _, inv := range apiItems(t, j.stack, j.f.Tenant.Human, "/v1/supplier-invoices?supplier_id="+supplier.String()) {
		evidence = append(evidence, map[string]any{"kind": "supplier_invoice", "document_id": inv["id"]})
	}
	if len(evidence) != 2 {
		t.Errorf("the supplier's invoices: got %d, want two", len(evidence))
	}
	return evidence
}

// press clicks what sel selects once the page has settled, and waits for
// text at an address holding part.
func press(t *testing.T, ctx context.Context, sel, part, text string) {
	t.Helper()
	if err := chromedp.Do(ctx, settled, chromedp.WaitVisible(chromedp.CSS(sel)), chromedp.Click(chromedp.CSS(sel))); err != nil {
		t.Fatalf("click %s: %v", sel, err)
	}
	waitForText(t, ctx, part, text)
}

// TestCloseJourneyInTheBrowser: the agent has explained the one flagged
// variance and proposed two accruals. The controller goes from the closes'
// list to the variance report, to the agent's comment, to the entry it
// cites and to what the agent read, and accepts it, which explains the
// row; then from the close to its accrual proposals, to an invoice the
// first rests on, and posts its parked entry, whose journal entry its page
// then opens; and rejects the second with a reason, which posts nothing.
// Every state passes axe.
func TestCloseJourneyInTheBrowser(t *testing.T) {
	browserCtx := browse(t)
	j := newCloseJourney(t)
	comment := ui.VarianceCommentsPath + "/" + j.explain(t)
	first, second := j.accrue(t)
	src := axe(t)
	signIn(t, browserCtx, j.stack)
	ctx, c := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(ctx, chromedp.Navigate(j.url+"/closing?legal_entity_id="+j.f.DE.String())); err != nil {
		t.Fatal(err)
	}
	page := "/closing/" + j.march.String()
	press(t, ctx, `main a[href="`+page+`"]`, page, "Checklist")
	decideVariance(t, ctx, src, page, comment)
	decideAccruals(t, ctx, src, page, ui.AccrualsPath+"/"+first, ui.AccrualsPath+"/"+second)
	for _, e := range c.errors() {
		t.Errorf("browser: %s", e)
	}

	var posted, cancelled int
	pgtest.Scan(t, `SELECT count(*) FILTER (WHERE status = 'posted' AND journal_entry_id IS NOT NULL), count(*) FILTER (WHERE status = 'cancelled' AND journal_entry_id IS NULL)
		FROM ledger.parked_entry WHERE tenant_id = $1`, []any{j.f.Tenant.ID}, &posted, &cancelled)
	if posted != 1 || cancelled != 1 {
		t.Errorf("the agent's parked entries at the journey's end: got %d posted and %d cancelled, want one of each", posted, cancelled)
	}
}

// decideVariance is the controller on the agent's explanation, from the
// close's page to the row explained.
func decideVariance(t *testing.T, ctx context.Context, src, page, comment string) {
	t.Helper()
	press(t, ctx, `main a[href^="`+page+`/variances"]`, page+"/variances", "Needs a comment")
	audit(t, ctx, src, "en", "ltr", 1280)
	press(t, ctx, `main td a[href^="`+page+`/comments?"]`, page+"/comments", varianceSaid)
	press(t, ctx, `main a[href="`+comment+`"]`, comment, varianceSaid)
	audit(t, ctx, src, "en", "ltr", 1280)
	shot(t, ctx, "journey-close-variance")
	press(t, ctx, `main a[href^="/journal/entries/"]`, "/journal/entries/", "900.00")
	back(t, ctx, comment)
	press(t, ctx, `main a[href^="`+ui.AgentSessionsPath+`/"]`, ui.AgentSessionsPath+"/", "proposeVarianceComment")
	back(t, ctx, comment)
	press(t, ctx, "#comment-accept-button", comment+"?done=accepted", "The comment is accepted: it explains the row.")
	waitForText(t, ctx, comment, "Decided by")
	press(t, ctx, `main a[href="`+page+`"]`, page, "Checklist")
	press(t, ctx, `main a[href^="`+page+`/variances"]`, page+"/variances", "Explained")
}

// decideAccruals is the controller on the two proposals, from the close's
// page: the first posted, the second rejected.
func decideAccruals(t *testing.T, ctx context.Context, src, page, first, second string) {
	t.Helper()
	press(t, ctx, `main a[href="`+page+`"]`, page, "Checklist")
	press(t, ctx, `main a[href^="`+ui.AccrualsPath+`?"]`, ui.AccrualsPath, "Storage of March")
	press(t, ctx, `main a[href="`+first+`"]`, first, accrualSaid)
	audit(t, ctx, src, "en", "ltr", 1280)
	shot(t, ctx, "journey-close-accrual")
	press(t, ctx, `main a[href^="/invoices/0"]`, "/invoices/0", "STORAGE-")
	back(t, ctx, first)
	press(t, ctx, `main a[href^="`+ui.AgentSessionsPath+`/"]`, ui.AgentSessionsPath+"/", "proposeAccrual")
	back(t, ctx, first)
	press(t, ctx, "#accrual-parked-button", "/journal/parked/", "20.00")
	press(t, ctx, "#parked-post-button", "done=posted", "The entry is posted.")
	back(t, ctx, first)
	waitForText(t, ctx, first, "Accepted: a person posted its parked entry.")
	press(t, ctx, `main a[href^="/journal/entries/"]`, "/journal/entries/", "20.00")

	back(t, ctx, second)
	if err := chromedp.Do(ctx, settled, chromedp.SendKeys(chromedp.CSS("#accrual-reject-text"), "The contract ended in February.")); err != nil {
		t.Fatal(err)
	}
	press(t, ctx, "#accrual-reject-button", second+"?done=rejected", "The contract ended in February.")
	audit(t, ctx, src, "en", "ltr", 1280)
}

// back opens the page at path again, as the browser's own back does.
func back(t *testing.T, ctx context.Context, path string) {
	t.Helper()
	base, err := chromedp.Run(ctx, chromedp.Evaluate[string]("location.origin"))
	if err != nil {
		t.Fatal(err)
	}
	if err := chromedp.Do(ctx, chromedp.Navigate(base+path)); err != nil {
		t.Fatal(err)
	}
}
