package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/apitools"
	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/llm/llmtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/authn/authntest"
	"github.com/mustie7iy/agentic-erp/internal/platform/blobstore"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/receiptagent"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Agent journey 2 (docs/demo-script.md, Journey 2; ADR-0063 As built
// V008): bank statement lines matched to customer invoices, the rules
// first, the receipt matching agent for what they leave, a person
// deciding each proposal, played through the workspace's own pages. The
// agent runs as erp agent receipt-match runs it, with its own pass
// against the same API; its model is the scripted stand-in, which reads
// the items from the agent's own tool result.

// receiptJourney is a company whose statement of the day holds three
// customer payments nobody has matched, and five open invoices.
type receiptJourney struct {
	stack
	f         fixture.Env
	statement uuid.UUID
}

func newReceiptJourney(t *testing.T) receiptJourney {
	t.Helper()
	f := fixture.NewWith(t, nil, withReceivables, append([]string{"tenancy.org.read", "partner.supplier.read", "receivables.invoice.read",
		"receivables.payment.apply", "receivables.receipt.propose", "ledger.entry.read", "ledger.entry.post"}, fixture.StatementPermissions...)...)
	f.Tenant.AllCompanies(t, f.Tenant.Agent)
	objects := blobstore.Dir{Root: t.TempDir()}
	customer := f.Customer(t, "C4711", "Northwind Traders")
	pgtest.Exec(t, `INSERT INTO partner.customer_company (tenant_id, partner_id, legal_entity_id, reconciliation_account_id, payment_term_code, created_by, updated_by)
		VALUES ($1, $2, $3, $4, 'NT30', $5, $5)`, f.Tenant.ID, customer, f.DE, f.Account(t, "2000", "120000"), f.Tenant.Human.ID)
	// In this order no run of the oldest items adds up to the second or third payment, which the rules would propose.
	for i, amount := range []string{"40.00", "12.50", "18.75", "9.60", "11.15"} {
		ref := fmt.Sprintf("INV-2026-%d", 701+i)
		f.Must(201, "POST", "/v1/journal-entries", fmt.Sprintf(`{"legal_entity_id": %q, "document_date": "2026-04-10", "posting_date": "2026-04-10",
			"currency": "EUR", "reference": %q, "lines": [{"account_id": %q, "partner_id": %q, "amount": {"amount": %q, "currency": "EUR"}},
			{"account_id": %q, "amount": {"amount": %q, "currency": "EUR"}}]}`, f.DE, ref, f.Account(t, "2000", "120000"), customer, amount,
			f.Account(t, "2000", "400000"), "-"+amount), "")
	}
	line := func(amount, payer, text string) string {
		return ":61:2604170417C" + amount + "NTRFNONREF//R1\n:86:/NAME/" + payer + "/REMI/" + text + "\n"
	}
	statement := f.ImportStatement(t, objects, fixture.MT940("R1", "1", "0,00", "260416", "92,00", "260417",
		line("40,00", "NORTHWIND TRADERS", "INV-2026-701"), line("29,90", "NORTHWIND TRADERS", "TWO APRIL INVOICES"),
		line("22,10", "HARBOUR PROPERTIES", "DEPOSIT RETURN UNIT 14")))[0]
	return receiptJourney{f: f, statement: statement,
		stack: stackWith(t, f.Tenant, f.Approver, func(cfg *app.Config) { cfg.Objects = objects })}
}

// waiting are the company's receipts not yet applied, by amount: their
// journal entries' ids.
func (j receiptJourney) waiting(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, r := range apiItems(t, j.stack, j.f.Tenant.Human, "/v1/unapplied-receipts?legal_entity_id="+j.f.DE.String()) {
		out[fmt.Sprint(r["amount"].(map[string]any)["amount"])] = fmt.Sprint(r["journal_entry_id"])
	}
	return out
}

// open is the page of the open proposal for the receipt.
func (j receiptJourney) open(t *testing.T, receipt string) string {
	t.Helper()
	found := apiItems(t, j.stack, j.f.Tenant.Human, "/v1/receipt-proposals?status=open&legal_entity_id="+j.f.DE.String()+"&receipt_journal_entry_id="+receipt)
	if len(found) != 1 {
		t.Fatalf("open proposals of receipt %s: got %d, want one", receipt, len(found))
	}
	return ui.ReceiptProposalPath(fmt.Sprint(found[0]["id"]))
}

// send fills the page's form and sends it as a person does, and returns
// the page it lands on.
func (j receiptJourney) send(t *testing.T, v *visitor, page, form string, typed map[string]string) reply {
	t.Helper()
	f := formOf(t, v.get(page), form)
	for name, value := range typed {
		f.set(t, name, value)
	}
	r := v.follow(f.submit(v, nil))
	if r.status != 200 {
		t.Fatalf("%s sent from %s: got %d, want 200 (%s)", form, page, r.status, mainText(r))
	}
	return r
}

// agent runs the receipt matching agent on the receipt; its model
// proposes the two items of the given amounts with the reason and
// confidence, found in what the agent read.
func (j receiptJourney) agent(t *testing.T, receipt, first, second, reason, confidence string) receiptagent.Result {
	t.Helper()
	srv := httptest.NewServer(j.api.Handler)
	t.Cleanup(srv.Close)
	company := j.f.DE.String()
	model := llmtest.New(t, llmtest.Tool(receiptagent.Reader, map[string]any{"id": receipt, "legal_entity_id": company}),
		llmtest.ToolFn(receiptagent.Proposer, func(conversation string) any {
			var read struct {
				Body struct {
					Items []struct {
						Customer string `json:"customer_id"`
						Year     int    `json:"fiscal_year"`
						Entry    string `json:"journal_entry_id"`
						Line     int    `json:"line_no"`
						Amount   struct{ Amount string }
					} `json:"open_items"`
				}
			}
			result := llmtest.LastToolResult(conversation)
			if err := json.Unmarshal([]byte(result), &read); err != nil {
				t.Errorf("what the agent read: %v in %s", err, result)
			}
			customer, items := "", []any{}
			for _, it := range read.Body.Items {
				if it.Amount.Amount == first || it.Amount.Amount == second {
					customer = it.Customer
					items = append(items, map[string]any{"fiscal_year": it.Year, "journal_entry_id": it.Entry, "line_no": it.Line})
				}
			}
			_, said, _ := strings.Cut(conversation, "session id is ")
			return map[string]any{"id": receipt, "body": map[string]any{"session_id": said[:36], "legal_entity_id": company, "customer_id": customer,
				"items": items, "reason": reason, "confidence": confidence}}
		}), llmtest.Final("A person decides."))
	token := j.is.TokenFor(t, authntest.User{Tenant: j.ten.ID, Subject: j.ten.Agent.Subject}, uuid.NewString())
	res, err := (&receiptagent.Agent{LLM: model.Runner(), API: &apitools.Client{BaseURL: srv.URL, Token: token}}).Match(context.Background(),
		receiptagent.Receipt{LegalEntity: company, Entry: receipt})
	if err != nil {
		t.Fatal(err)
	}
	if res.Proposal == "" {
		t.Fatalf("the agent's run: got %+v, want a proposal", res)
	}
	return res
}

// TestJourneyBankLinesToInvoices plays the journey end to end: the
// statement shows who paid and what each payment says; its three lines
// are matched as incoming payments and posted; the matching rules propose
// the payment that names its invoice, and leave two; the agent proposes
// those, each proposal naming the agent, its reason and its session; the
// person accepts the first two, which clears their invoices, and rejects
// the third, whose receipt still waits.
func TestJourneyBankLinesToInvoices(t *testing.T) {
	endToEnd(t)
	j := newReceiptJourney(t)
	v := visiting(t, j.stack)
	company := j.f.DE.String()
	page := statementPage(j.statement)
	shows(t, v.get(page), "TWO APRIL INVOICES", "NORTHWIND TRADERS", "HARBOUR PROPERTIES", "DEPOSIT RETURN UNIT 14")
	for range 3 { // the first line not yet decided, each time
		j.send(t, v, page, page+"/match", map[string]string{"target": "incoming", "comment": "A customer pays."})
		shows(t, j.send(t, v, page, page+"/post", nil), "The line is posted.")
	}
	waiting := j.waiting(t)
	if len(waiting) != 3 {
		t.Fatalf("receipts waiting: got %v, want the three payments", waiting)
	}

	ran := j.send(t, v, ui.UnappliedArReceiptsFor(url.Values{ui.FieldCompany: {company}}), "receipt-proposals-run", nil)
	shows(t, ran, "Receipts looked at: 3. Proposals made: 1.", "Rule: invoice named in the payment's text", "High")
	done := j.send(t, v, j.open(t, waiting["40.00"]), "receipt-proposal-accept", nil)
	shows(t, done, "The proposal is accepted and the receipt applied.")

	const reason = "Two invoices of the payer add up to the payment, as its text says."
	run := j.agent(t, waiting["29.90"], "18.75", "11.15", reason, "medium")
	j.agent(t, waiting["22.10"], "12.50", "9.60", "Only the amounts fit.", "low")
	shows(t, v.get(ui.ReceiptProposalsFor(url.Values{ui.FieldCompany: {company}})), "Assistant: an agent, not a rule", "Medium", "Low", "29.90", "22.10")
	proposal := j.open(t, waiting["29.90"])
	r := v.get(proposal)
	shows(t, r, reason, "Proposed by", "18.75", "11.15", "29.90")
	session := ui.AgentSessionPath(run.Session)
	if !strings.Contains(r.body, `href="`+session+`"`) || !strings.Contains(r.body, `href="`+page) {
		t.Error("the assistant's proposal: got no link to the agent's session or to the bank statement")
	}
	shows(t, v.get(session), receiptagent.Reader, receiptagent.Proposer)
	shows(t, j.send(t, v, proposal, "receipt-proposal-accept", nil), "The proposal is accepted and the receipt applied.", "Incoming payment")
	shows(t, j.send(t, v, j.open(t, waiting["22.10"]), "receipt-proposal-reject", map[string]string{ui.FieldComment: "Our deposit back from the landlord."}),
		"The proposal is rejected.", "Our deposit back from the landlord.")

	if left := j.waiting(t); len(left) != 1 || left["22.10"] == "" {
		t.Errorf("receipts waiting after the decisions: got %v, want the rejected one alone", left)
	}
	var rules []string
	for _, it := range apiItems(t, j.stack, j.f.Tenant.Human, "/v1/receipt-proposals?status=accepted&legal_entity_id="+company) {
		rules = append(rules, fmt.Sprint(it["rule"]))
	}
	if len(rules) != 2 {
		t.Errorf("accepted proposals: got %v, want the rule's and the assistant's", rules)
	}
	var open []string
	for _, it := range apiItems(t, j.stack, j.f.Tenant.Human, "/v1/open-items?legal_entity_id="+company+"&account_id="+j.f.Account(t, "2000", "120000").String()) {
		open = append(open, fmt.Sprint(it["reference"]))
	}
	slices.Sort(open)
	if strings.Join(open, " ") != "INV-2026-702 INV-2026-704" {
		t.Errorf("open invoices after the decisions: got %v, want the two of the rejected proposal", open)
	}
}

// TestAssistantProposalInTheBrowser: the assistant's proposal, naming its
// agent, and the statement with who paid, in English, French and the
// right-to-left pseudo-locale.
func TestAssistantProposalInTheBrowser(t *testing.T) {
	endToEnd(t)
	j := newReceiptJourney(t)
	v := visiting(t, j.stack)
	page := statementPage(j.statement)
	for range 2 {
		j.send(t, v, page, page+"/match", map[string]string{"target": "incoming", "comment": "A customer pays."})
		j.send(t, v, page, page+"/post", nil)
	}
	receipt := j.waiting(t)["29.90"]
	j.agent(t, receipt, "18.75", "11.15", "Two invoices of the payer add up to the payment.", "medium")
	checkScrfinPages(t, j.stack, []string{j.open(t, receipt), page}, []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}
