package integration_test

import (
	"fmt"
	"math/big"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// TestMigratedLimitWithAdvance (batch 113 S, A008 x V005 of batch 112 F):
// a customer whose credit limit a run took over from SAP is asked for a
// down payment and receives it; its credit exposure is checked against
// the limit taken over, active at once, and counts the advance as one
// more open item, a credit that lowers the exposure by the gross amount
// received (ADR-0063 As built A011, batch 113 F): the advance of 59.50
// with output tax A1 at 19%, 9.50 of it tax, lowers the exposure by the
// 59.50, not by its net 50.00.
func TestMigratedLimitWithAdvance(t *testing.T) {
	e := customerSetupWith(t, func(doc *config.Config) {
		withAdvances(doc)
		creditConfig(doc)
		de := doc.Company("2000")
		de.ChartOfAccounts = append(de.ChartOfAccounts, config.Account{Number: "230000", Name: "Output tax", Type: config.Liability})
		de.TaxCodes = append(de.TaxCodes, config.TaxCode{Code: "A1", Description: "Output tax, standard rate", Direction: config.TaxOutput,
			Components: []config.TaxComponent{{Key: "vat", AccountKey: config.KeyOutput, Account: "230000",
				Rates: []config.TaxRate{{RatePercent: "19", ValidFrom: "2026-01-01"}}}}})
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
		`"amount": {"amount": "59.50", "currency": "EUR"}, "due_date": "2026-04-15", "tax_code": "A1"}`, e.DE, customer), "")
	if got := moneyField(t, dp, "tax_amount"); got.Cmp(big.NewRat(950, 100)) != 0 {
		t.Fatalf("the advance's tax: got %s, want 9.50", got.FloatString(2))
	}
	receipt := e.bankReceipt(t, 5950, time.Date(2026, 4, 10, 0, 0, 0, 0, time.UTC))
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
	if got, want := moneyField(t, after, "exposure"), new(big.Rat).Sub(moneyField(t, before, "exposure"), big.NewRat(5950, 100)); got.Cmp(want) != 0 {
		t.Errorf("the exposure: got %s, want %s, lowered by the 59.50 received, tax included", got.FloatString(2), want.FloatString(2))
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

// TestTermsTakeOverBesideHoldAndRegistration (batch 113 S, A008 x V494
// and A002 of batch 113 F): customers a first run took over without
// their credit and dunning data are put under a legal hold (Kunde Eins)
// and given a legal registration (Gesperrt KG, as the partner API writes
// it); a later run takes their credit limit and dunning block over, and
// leaves the hold active and the registration and the partners as they
// were: a hold keeps the partner from deletion, not from new limits or
// blocks, and the take-over writes no partner data.
func TestTermsTakeOverBesideHoldAndRegistration(t *testing.T) {
	e := customerSetupWith(t, creditConfig, slices.Concat(creditPerms, []string{"records.legal_hold.manage", "records.retention.read"})...)
	first := withCredit()
	first.KNKK, first.KNB5 = nil, nil
	write(t, e.dir, "credit.json", first)
	conn := e.connector(t, "credit.json")
	if _, got := e.act(t, e.run(t, conn, "documents", false, e.DE.String()), "start"); got["status"] != "loaded" {
		t.Fatalf("status: got %v (%v %v), want loaded", got["status"], quality(got), loadIssues(got))
	}
	kunde, gesperrt := e.partnerByName(t, "Kunde Eins"), e.partnerByName(t, "Gesperrt KG")
	tag := func(p map[string]any) string {
		t.Helper()
		_, tag := e.Must(200, "GET", fmt.Sprintf("/v1/business-partners/%s", p["id"]), "", "")
		return tag
	}
	tags := []string{tag(kunde), tag(gesperrt)}
	hold, _ := e.Must(201, "POST", "/v1/legal-holds", fmt.Sprintf(`{"scope": "business_partner", "partner_id": %q, "reason": "Dispute over the 2025 invoices"}`,
		kunde["id"]), "")
	gid := uuid.MustParse(gesperrt["id"].(string))
	pgtest.Exec(t, `INSERT INTO partner.legal_registration (tenant_id, partner_id, type, identifier_cipher, identifier_last4, created_by, updated_by)
		VALUES ($1, $2, 'EID', $3, '67-1', $4, $4)`, e.Tenant.ID, gid, apitest.Seal(t, e.Tenant.ID, "784-1980-1234567-1"), e.Tenant.Human.ID)
	write(t, e.dir, "credit.json", withCredit())
	if _, got := e.act(t, e.run(t, conn, "documents", false, e.DE.String()), "start"); got["status"] != "loaded" {
		t.Fatalf("the later run: got %v (%v %v), want loaded", got["status"], quality(got), loadIssues(got))
	}
	if g, w := strings.Join(e.creditLimits(t), "; "), "Kunde Eins 1500.00 active 2026-12-31; Tiny GmbH 0.00 active <nil>"; g != w {
		t.Errorf("credit limits: got %s, want %s", g, w)
	}
	if blocks, _ := e.dunningBlocks(t); strings.Join(blocks, "; ") != "Gesperrt KG Disputed in SAP 2100-12-31; Kunde Eins Disputed in SAP 2100-12-31" {
		t.Errorf("dunning blocks: got %s, want Gesperrt KG's and Kunde Eins's", strings.Join(blocks, "; "))
	}
	if got, _ := e.Must(200, "GET", fmt.Sprintf("/v1/legal-holds/%s", hold["id"]), "", ""); got["status"] != "active" {
		t.Errorf("the hold: got %v, want active", got["status"])
	}
	var kind, last4 string
	var version int
	pgtest.Scan(t, `SELECT type, identifier_last4, version FROM partner.legal_registration WHERE partner_id = $1`, []any{gid}, &kind, &last4, &version)
	if got, want := fmt.Sprint(kind, " ", last4, " ", version), "EID 67-1 1"; got != want {
		t.Errorf("the registration: got %s, want %s, as recorded", got, want)
	}
	for i, p := range []map[string]any{kunde, gesperrt} {
		if got := tag(p); got != tags[i] {
			t.Errorf("%v's version: got %s, want %s, unchanged", p["name"], got, tags[i])
		}
	}
}
