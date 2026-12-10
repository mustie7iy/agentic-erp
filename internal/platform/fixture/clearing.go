package fixture

import (
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// OpenItem is the open item of the amount among company 2000's, as the
// API lists it (listOpenItems' JSON: its account, partner, entry and
// line), read as the requester (ledger.entry.read).
func (e Env) OpenItem(tb testing.TB, amount string) map[string]any {
	tb.Helper()
	page, _ := e.Must(200, "GET", "/v1/open-items?page_size=200&legal_entity_id="+e.DE.String(), "", "")
	for _, it := range apitest.List(tb, page, "items") {
		if m := it.(map[string]any); apitest.Object(tb, m, "amount")["amount"] == amount {
			return m
		}
	}
	tb.Fatalf("the open item of %s: not among company 2000's open items %v", amount, page["items"])
	return nil
}

// PaidByHand posts, through the API, a debit of the amount in EUR on 12
// March 2026 to the account and partner of the open item, against company
// 2000's bank: what clears the item, or a part of it (ledger.entry.post).
// It returns the debit's open item.
func (e Env) PaidByHand(tb testing.TB, item map[string]any, amount string) map[string]any {
	tb.Helper()
	e.Must(201, "POST", "/v1/journal-entries", fmt.Sprintf(`{"legal_entity_id": %q, "document_date": "2026-03-12", "posting_date": "2026-03-12",
		"currency": "EUR", "header_text": "Paid by hand", "lines": [{"account_id": %q, "partner_id": %q, "amount": {"amount": %q, "currency": "EUR"}},
		{"account_id": %q, "amount": {"amount": "-%s", "currency": "EUR"}}]}`, e.DE, apitest.String(tb, item, "account_id"),
		apitest.String(tb, item, "partner_id"), amount, e.Account(tb, "2000", "100000"), amount), "")
	return e.OpenItem(tb, amount)
}

// ClearedInvoice posts the supplier's invoice of the amounts in company
// 2000 (Payable), pays it by hand and clears the two items against each
// other on 20 March 2026, through the API (ledger.clearing.post): the
// clearing's id.
func (e Env) ClearedInvoice(tb testing.TB, supplier uuid.UUID, ref, net, tax, gross string) uuid.UUID {
	tb.Helper()
	e.Payable(tb, supplier, ref, net, tax, gross)
	invoice := e.OpenItem(tb, "-"+gross)
	ref2 := func(it map[string]any) string {
		return fmt.Sprintf(`{"fiscal_year": %s, "journal_entry_id": %q, "line_no": %s}`, jsonNumber(it["fiscal_year"]),
			apitest.String(tb, it, "journal_entry_id"), jsonNumber(it["line_no"]))
	}
	made, _ := e.Must(201, "POST", "/v1/clearings", fmt.Sprintf(`{"legal_entity_id": %q, "clearing_date": "2026-03-20", "items": [%s, %s]}`,
		e.DE, ref2(invoice), ref2(e.PaidByHand(tb, invoice, gross))), "")
	return uuid.MustParse(apitest.String(tb, made, "id"))
}

// EntryTemplate saves, through the API as by (ledger.entry.park), a
// recurring entry template of company 2000 of the name: office rent of
// EUR 1,000.00 from the bank, with the schedule given as the JSON of the
// request's schedule ("" for none). It returns the template's id.
func (e Env) EntryTemplate(tb testing.TB, by pgtest.Actor, name, schedule string) uuid.UUID {
	tb.Helper()
	if schedule != "" {
		schedule = `, "schedule": ` + schedule
	}
	made, _ := e.As(by).Must(201, "POST", "/v1/entry-templates", fmt.Sprintf(`{"legal_entity_id": %q, "name": %q, "currency": "EUR", "reference": "RENT",
		"header_text": "Office rent"%s, "lines": [{"account_id": %q, "amount": {"amount": "1000.00", "currency": "EUR"}},
		{"account_id": %q, "amount": {"amount": "-1000.00", "currency": "EUR"}}]}`, e.DE, name, schedule, e.Account(tb, "2000", "520000"),
		e.Account(tb, "2000", "100000")), "")
	return uuid.MustParse(apitest.String(tb, made, "id"))
}
