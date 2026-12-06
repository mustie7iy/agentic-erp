package integration_test

import (
	"fmt"
	"math/big"
	"slices"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/money"
)

// TestMigratedLimitWithAdvance (batch 113 S, A008 x V005 of batch 112 F):
// a customer whose credit limit a run took over from SAP is asked for a
// down payment and receives it; its credit exposure is checked against
// the limit taken over, active at once, and counts the advance as one
// more open item, a credit that lowers the exposure. The test pins no
// figure of the advance in the exposure, only that the exposure and the
// limit agree with what the exposure itself reads, so the rule by which
// the advance counts (ADR-0066, ADR-0063 As built V005) stays the
// exposure's own.
func TestMigratedLimitWithAdvance(t *testing.T) {
	e := customerSetupWith(t, func(doc *config.Config) {
		withAdvances(doc)
		creditConfig(doc)
	}, slices.Concat(creditPerms, []string{"receivables.down_payment.request", "receivables.payment.apply", "receivables.invoice.read"})...)
	write(t, e.dir, "credit.json", withCredit())
	conn := e.connector(t, "credit.json")
	if _, got := e.act(t, e.run(t, conn, "documents", false, e.DE.String()), "start"); got["status"] != "loaded" {
		t.Fatalf("status: got %v (%v %v), want loaded", got["status"], quality(got), loadIssues(got))
	}
	customer := e.partnerByName(t, "Kunde Eins")["id"].(string)
	exposure := func() map[string]any {
		t.Helper()
		got, _ := e.Must(200, "GET", "/v1/credit-exposure?legal_entity_id="+e.DE.String()+"&customer_id="+customer, "", "")
		return got
	}
	before := exposure()
	dp, _ := e.Must(201, "POST", "/v1/customer-down-payments", fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, `+
		`"amount": {"amount": "50.00", "currency": "EUR"}, "due_date": "2026-04-15"}`, e.DE, customer), "")
	receipt := e.bankReceipt(t, 5000, time.Date(2026, 4, 10, 0, 0, 0, 0, time.UTC))
	received, _ := e.Must(200, "POST", fmt.Sprintf("/v1/customer-down-payments/%s:receive", dp["id"]),
		fmt.Sprintf(`{"receipt_journal_entry_id": %q, "posting_date": "2026-04-10"}`, receipt), fmt.Sprintf(`"%v"`, dp["version"]))
	if received["status"] != "received" {
		t.Fatalf("the advance: got %v, want received", received["status"])
	}
	after := exposure()
	expectFields(t, "the exposure with the advance", after, map[string]any{"has_limit": true, "is_within_limit": true,
		"open_item_count": before["open_item_count"].(float64) + 1})
	if got := moneyField(t, after, "limit"); got.Cmp(big.NewRat(1500, 1)) != 0 {
		t.Errorf("the limit: got %s, want the 1500.00 EUR taken over", got.FloatString(2))
	}
	if got, was := moneyField(t, after, "exposure"), moneyField(t, before, "exposure"); got.Cmp(was) >= 0 {
		t.Errorf("the exposure: got %s, want it below %s, the advance a credit", got.FloatString(2), was.FloatString(2))
	}
	limit, exp := moneyField(t, after, "limit"), moneyField(t, after, "exposure")
	if got, want := moneyField(t, after, "available"), new(big.Rat).Sub(limit, exp); got.Cmp(want) != 0 {
		t.Errorf("available: got %s, want the limit less the exposure, %s", got.FloatString(2), want.FloatString(2))
	}
}

// moneyField is the amount of the Money field name of m, in EUR.
func moneyField(t *testing.T, m map[string]any, name string) *big.Rat {
	t.Helper()
	f, ok := m[name].(map[string]any)
	if !ok {
		t.Fatalf("%s: got %v, want an amount", name, m[name])
	}
	if f["currency"] != "EUR" {
		t.Errorf("%s: got currency %v, want EUR", name, f["currency"])
	}
	r, err := money.ParsePlain(fmt.Sprint(f["amount"]))
	if err != nil {
		t.Fatalf("%s: got %v: %v", name, f["amount"], err)
	}
	return r
}
