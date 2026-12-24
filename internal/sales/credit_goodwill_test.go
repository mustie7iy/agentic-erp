package sales_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/sales"
)

// goodwill is the JSON of a request without a billing document for
// company 2000's customer in EUR with one item of the amount, naming the
// extra fields of the item given.
func (e env) goodwill(kind, amount, extra string) string {
	return fmt.Sprintf(`{"kind": %q, "legal_entity_id": %q, "customer_id": %q, "currency": "EUR", "reason": "Goodwill",
		"items": [{"description": "Late delivery", "net_amount": {"amount": %q, "currency": "EUR"}%s}]}`, kind, e.DE, e.customer, amount, extra)
}

// TestGoodwillCreditUnderMemoRules (V303b acceptance): under memo rules a
// goodwill credit naming no invoice bears no tax: an item naming a tax
// code is refused, one naming no account takes the goodwill expense
// account, and it posts a credit memo without tax to it; a debit memo
// request without a billing document names its accounts as before.
func TestGoodwillCreditUnderMemoRules(t *testing.T) {
	e := memoSetup(t)
	got := e.Problem(422, "sales.goodwill_without_tax", "POST", creditRequests, e.goodwill("credit_memo", "20.00", `, "tax_code": "A1"`), "")
	if f := field(got); f != "items[0].tax_code" {
		t.Errorf("field: got %v, want items[0].tax_code", f)
	}
	late := strings.Replace(e.goodwill("credit_memo", "20.00", ""), `"items"`, `"event_date": "2099-01-01", "items"`, 1)
	if f := field(e.Problem(422, "sales.event_after_request", "POST", creditRequests, late, "")); f != "event_date" {
		t.Errorf("an event after the request: field %v, want event_date", f)
	}
	got = e.Problem(422, "request.validation_failed", "POST", creditRequests, e.goodwill("debit_memo", "20.00", ""), "")
	if f := field(got); f != "items[0].account_id" {
		t.Errorf("a debit naming no account: field %v, want items[0].account_id", f)
	}
	created, _ := e.Must(201, "POST", creditRequests, e.goodwill("credit_memo", "20.00", ""), "")
	if a := items(t, created)[0]["account_number"]; a != "540000" {
		t.Errorf("the item's account: got %v, want the goodwill account 540000", a)
	}
	id := created["id"].(string)
	e.Must(200, "POST", creditRequests+"/"+id+":release", "", `"1"`)
	posted, _ := e.Must(200, "POST", creditPosting(id), `{"posting_date": "2026-03-12"}`, `"2"`)
	memo := e.creditMemoOf(t, posted)
	if a := amount(t, memo, "tax_amount"); a != "0.00 EUR" {
		t.Errorf("the credit memo's tax: got %s, want none", a)
	}
	if lines := e.entryLines(t, posted["journal_entry_id"]); lines != "120000 -2000 - t; 540000 2000 - f" {
		t.Errorf("the credit memo's lines: got %s, want the customer credited and goodwill debited", lines)
	}
	if _, ok := posted["tax_document_deadline"]; ok {
		t.Errorf("deadline: got %v, want none for a credit without tax", posted["tax_document_deadline"])
	}
}

// TestCreditTaxChoice (V303b): where memo rules leave the tax optional a
// credit memo request against a billing document credits its tax share by
// default or the net amount alone without tax; the choice is refused on a
// request without a billing document, on a debit memo request, an
// unknown one, and where the rules make the tax mandatory.
func TestCreditTaxChoice(t *testing.T) {
	e := memoSetupWith(t, func(m *config.MemoTax) {
		m.PriceReduction, m.CreditNoteDays, m.IncreaseRateDate, m.AdditionalDocument = config.PriceReductionOptional, 0, config.RateDatePaidOrDue, config.AdditionalInvoice
	})
	_, doc, _ := e.postedOrder(t, []string{e.item(line{quantity: "3", code: "A1"})}, "1 3 EA")
	with := func(choice string) string {
		return strings.Replace(byAmount(doc, "Goodwill", "1 5.00"), `"items"`, `"credit_tax": "`+choice+`", "items"`, 1)
	}
	for _, c := range []struct{ choice, tax string }{{"with_tax", "0.95 EUR"}, {"without_tax", "0.00 EUR"}} {
		t.Run(c.choice, func(t *testing.T) {
			id := e.approvedRequest(t, with(c.choice))["id"].(string)
			posted, _ := e.In(t).Must(200, "POST", creditPosting(id), `{"posting_date": "2026-03-12"}`, `"2"`)
			fields(t, posted, map[string]any{"credit_tax": c.choice})
			if a := amount(t, e.creditMemoOf(t, posted), "tax_amount"); a != c.tax {
				t.Errorf("the credit memo's tax: got %s, want %s", a, c.tax)
			}
			if _, ok := posted["tax_document_deadline"]; ok {
				t.Error("deadline: got one, want none where the rules count no days")
			}
		})
	}
	for _, c := range []struct{ name, body, code string }{
		{"without a billing document", strings.Replace(e.goodwill("credit_memo", "5.00", ""), `"items"`, `"credit_tax": "without_tax", "items"`, 1),
			"sales.credit_memo_request_basis"},
		{"a debit memo request", strings.Replace(with("without_tax"), `{"billing_document_id"`, `{"kind": "debit_memo", "billing_document_id"`, 1),
			"sales.credit_tax_not_optional"},
		{"an unknown choice", with("half"), "request.validation_failed"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if f := field(e.In(t).Problem(422, c.code, "POST", creditRequests, c.body, "")); f != "credit_tax" {
				t.Errorf("field: got %v, want credit_tax", f)
			}
		})
	}
	t.Run("where the tax is mandatory", func(t *testing.T) {
		m := memoSetup(t)
		_, doc, _ := m.postedOrder(t, []string{m.item(line{quantity: "3", code: "A1"})}, "1 3 EA")
		body := strings.Replace(byAmount(doc, "Goodwill", "1 5.00"), `"items"`, `"credit_tax": "without_tax", "items"`, 1)
		m.Problem(422, "sales.credit_tax_not_optional", "POST", creditRequests, body, "")
	})
}

// changedRules is the settings port reading company 2000's memo rules
// changed by the function, as after a later pack version: the document is
// read afresh and copied, so the stored one is left as it is.
type changedRules struct {
	sales.Settings
	change func(co *config.Company)
}

func (c changedRules) Document(ctx context.Context) (*config.Config, int32, error) {
	doc, v, err := c.Settings.Document(ctx)
	if err != nil || doc == nil {
		return doc, v, err
	}
	cp := *doc
	cp.Companies = append([]config.Company(nil), doc.Companies...)
	c.change(cp.Company("2000"))
	return &cp, v, err
}

// TestCreditTaxChoiceNoLongerOptional (V303b): a request that chose to
// credit without tax where the rules left it optional is refused at
// posting (409 sales.credit_tax_not_optional) when the company's rules
// no longer leave it optional, whether they make the tax mandatory or are
// gone; nothing posts.
func TestCreditTaxChoiceNoLongerOptional(t *testing.T) {
	e := memoSetupWith(t, func(m *config.MemoTax) {
		m.PriceReduction, m.CreditNoteDays, m.IncreaseRateDate, m.AdditionalDocument = config.PriceReductionOptional, 0, config.RateDatePaidOrDue, config.AdditionalInvoice
	})
	_, doc, _ := e.postedOrder(t, []string{e.item(line{quantity: "3", code: "A1"})}, "1 3 EA")
	body := strings.Replace(byAmount(doc, "Goodwill", "1 5.00"), `"items"`, `"credit_tax": "without_tax", "items"`, 1)
	for _, c := range []struct {
		name   string
		change func(co *config.Company)
	}{
		{"mandatory", func(co *config.Company) {
			m := *co.TaxSettings.Memos
			m.PriceReduction = config.PriceReductionMandatory
			co.TaxSettings.Memos = &m
		}},
		{"no rules", func(co *config.Company) { co.TaxSettings.Memos = nil }},
	} {
		t.Run(c.name, func(t *testing.T) {
			id := uuid.MustParse(e.approvedRequest(t, body)["id"].(string))
			h := endpoints(t, time.Now())
			h.Settings = changedRules{h.Settings, c.change}
			err := apitest.InRequest(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
				_, err := h.PostCreditMemoRequest(ctx, gen.OptCreditMemoRequestPost{}, gen.PostCreditMemoRequestParams{ID: id, IfMatch: `"2"`})
				return err
			})
			if p := problem.From(err); p == nil || p.Status != 409 || p.Code != "sales.credit_tax_not_optional" {
				t.Errorf("got %v, want 409 sales.credit_tax_not_optional", err)
			}
			got, _ := e.Must(200, "GET", creditRequests+"/"+id.String(), "", "")
			if got["status"] != "approved" {
				t.Errorf("status: got %v, want approved", got["status"])
			}
		})
	}
}

// TestTaxDocumentDeadline (V303b): under memo rules counting 14 days a
// posted tax credit note's request names the date it was due by, its
// event's date plus the days, and whether it posted late, a warning; an
// event after the request is refused.
func TestTaxDocumentDeadline(t *testing.T) {
	e := memoSetup(t)
	_, doc, _ := e.postedOrder(t, []string{e.item(line{quantity: "3", code: "A1"})}, "1 3 EA")
	event := func(day string) string {
		return strings.Replace(byAmount(doc, "Goodwill", "1 5.00"), `"items"`, `"event_date": "`+day+`", "items"`, 1)
	}
	for _, c := range []struct {
		event, deadline string
		late            bool
	}{{"2026-03-01", "2026-03-15", false}, {"2026-02-01", "2026-02-15", true}} {
		t.Run(c.event, func(t *testing.T) {
			id := e.approvedRequest(t, event(c.event))["id"].(string)
			posted, _ := e.In(t).Must(200, "POST", creditPosting(id), `{"posting_date": "2026-03-12"}`, `"2"`)
			fields(t, posted, map[string]any{"event_date": c.event, "tax_document_deadline": c.deadline, "tax_document_late": c.late})
		})
	}
	tomorrow := time.Now().AddDate(0, 0, 2).Format(time.DateOnly)
	if f := field(e.Problem(422, "sales.event_after_request", "POST", creditRequests, event(tomorrow), "")); f != "event_date" {
		t.Errorf("field: got %v, want event_date", f)
	}
}

// noGoodwill is the accounts port with no goodwill expense account.
type noGoodwill struct{ sales.Accounts }

func (noGoodwill) Determination(context.Context, uuid.UUID, string) (uuid.UUID, bool, error) {
	return uuid.Nil, false, nil
}

// TestGoodwillAccountMissing: memo rules whose company names no goodwill
// expense account, which configuration does not allow, fail the request
// rather than guess an account.
func TestGoodwillAccountMissing(t *testing.T) {
	e := memoSetup(t)
	h := endpoints(t, time.Now())
	h.Accounts = noGoodwill{h.Accounts}
	call := func(ctx context.Context) error {
		_, err := h.CreateCreditMemoRequest(ctx, &gen.CreditMemoRequestCreate{LegalEntityID: gen.NewOptUUID(e.DE), CustomerID: gen.NewOptUUID(e.customer),
			Currency: gen.NewOptString("EUR"), Reason: gen.NewOptString("Goodwill"),
			Items: []gen.CreditMemoRequestItemCreate{{Description: gen.NewOptString("Late"), NetAmount: gen.Money{Amount: "5.00", Currency: "EUR"}}}},
			gen.CreateCreditMemoRequestParams{})
		return err
	}
	if err := apitest.InRequest(t, e.Tenant, e.Tenant.Human, call); err == nil || !strings.Contains(err.Error(), "no goodwill_expense account") {
		t.Errorf("got %v, want the missing account named", err)
	}
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "create", func(ctx context.Context) error {
		_, err := endpoints(t, time.Now()).CreateCreditMemoRequest(ctx, &gen.CreditMemoRequestCreate{LegalEntityID: gen.NewOptUUID(e.DE),
			CustomerID: gen.NewOptUUID(e.customer), Currency: gen.NewOptString("EUR"), Reason: gen.NewOptString("Goodwill"),
			Items: []gen.CreditMemoRequestItemCreate{{Description: gen.NewOptString("Late"), NetAmount: gen.Money{Amount: "5.00", Currency: "EUR"}}}},
			gen.CreateCreditMemoRequestParams{})
		return err
	})
}
