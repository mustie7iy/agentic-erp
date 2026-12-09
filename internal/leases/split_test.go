package leases_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

const split = "/v1/lease-liability-split"

// splitEnv is setup's tenant whose company 2000 keeps a parallel ledger
// 2L, and who may post journal entries (the lessor's invoices for the
// payments, posted against the lease liability account).
func splitEnv(t *testing.T) env {
	t.Helper()
	return configured(t, true, fixture.Parallel, append([]string{"ledger.entry.post"}, perms...)...)
}

// splitAt is the split of company 2000 at the key date, in the ledger
// given by its query parameter (none: the leading one).
func (e env) splitAt(t *testing.T, keyDate, ledger string) map[string]any {
	t.Helper()
	got, _ := e.Must(200, "GET", split+"?legal_entity_id="+e.DE.String()+"&key_date="+keyDate+ledger, "", "")
	return got
}

// closingAt is the closing liability of the contract's last schedule line
// ending on or before the day, in minor units.
func (e env) closingAt(t *testing.T, id, day string) int64 {
	t.Helper()
	var closing int64
	pgtest.Scan(t, `SELECT closing_liability FROM leases.schedule_line WHERE tenant_id = $1 AND contract_id = $2 AND period_end <= $3
		ORDER BY line_no DESC LIMIT 1`, []any{e.Tenant.ID, id, day}, &closing)
	return closing
}

// payLessor posts the lessor's invoice for the amount against the lease
// liability account on the day, in every ledger, as a person would.
func (e env) payLessor(t *testing.T, day, amount string) {
	t.Helper()
	e.Must(201, "POST", "/v1/journal-entries", fmt.Sprintf(`{"legal_entity_id": %q, "document_date": %q, "posting_date": %q, "currency": "EUR",
		"lines": [{"account_id": %q, "amount": {"amount": %q, "currency": "EUR"}}, {"account_id": %q, "amount": {"amount": "-%s", "currency": "EUR"}}]}`,
		e.DE, day, day, e.liability, amount, e.Account(t, "2000", "100000"), amount), "")
}

// splitSums are the split's totals and reconciliation as "liability
// current non_current interest_not_posted | balance posted difference".
func splitSums(t *testing.T, s map[string]any) string {
	t.Helper()
	tot, _ := s["totals"].(map[string]any)
	rec, _ := s["reconciliation"].(map[string]any)
	return strings.Join([]string{amount(t, tot, "liability"), amount(t, tot, "current"), amount(t, tot, "non_current"),
		amount(t, tot, "interest_not_posted"), "|", amount(t, rec, "account_balance"), amount(t, rec, "posted_liability"),
		amount(t, rec, "difference")}, " ")
}

// TestLiabilitySplit (V103; ADR-0073 §11; IAS 1.69(c), IFRS 16.47(b)): the
// lease liability at a key date is what each active contract's schedule
// leaves outstanding then, its non-current part what it leaves twelve
// months later, its current part the rest, exactly; drafts and contracts
// commencing later are not in it. It reconciles to the lease liability
// account's balance in the ledger asked for: the interest no run posted
// and the payments due whose invoice is not posted against the account
// are the difference until they are.
func TestLiabilitySplit(t *testing.T) {
	e := splitEnv(t)
	id := e.active(t, office)
	e.active(t, yearly)
	e.create(t, office)
	e.active(t, lease{commencement: "2026-03-01", term: 12, amount: "10.00", frequency: "monthly", timing: "arrears", rate: "5"})
	interest1, _ := e.lineAmounts(t, id, 1, 1)

	before := e.splitAt(t, "2026-01-31", "")
	fields(t, before, map[string]any{"key_date": "2026-01-31", "current_until": "2027-01-31", "ledger_code": "0L", "company_code": "2000", "currency": "EUR"})
	items := rows(t, before, "items")
	if len(items) != 2 {
		t.Fatalf("items: got %d, want the two active contracts commenced by the key date", len(items))
	}
	office := items[0]
	if office["lease_contract_id"] != id {
		office = items[1]
	}
	fields(t, office, map[string]any{"commencement_date": "2026-01-01", "end_date": "2028-12-31", "cost_center_code": "CC-LEASE"})
	t.Run("the schedule's liability, split by it", func(t *testing.T) {
		liability, nonCurrent := e.closingAt(t, id, "2026-01-31"), e.closingAt(t, id, "2027-01-31")
		got := amount(t, office, "liability") + " " + amount(t, office, "non_current") + " " + amount(t, office, "current")
		if want := minor(liability) + " " + minor(nonCurrent) + " " + minor(liability-nonCurrent); got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	})
	t.Run("current and non-current add up to the liability", func(t *testing.T) {
		for _, m := range append(items, before["totals"].(map[string]any)) {
			l, c, n := minorOf(t, m, "liability"), minorOf(t, m, "current"), minorOf(t, m, "non_current")
			if c+n != l {
				t.Errorf("%v: got current %d + non-current %d = %d, want the liability %d", m["document_number"], c, n, c+n, l)
			}
		}
	})
	if got, want := amount(t, office, "interest_not_posted"), minor(interest1); got != want {
		t.Errorf("interest not posted before the run: got %s, want %s", got, want)
	}

	// The run posts January's interest; the lessor's invoices for the
	// payments due by then (1,000.00 and 100.00) are posted against the
	// account, so the split reconciles to the account to the cent.
	e.Must(201, "POST", runs, e.runBody(2026, 1), "")
	e.payLessor(t, "2026-01-15", "1100.00")
	for _, ledger := range []string{"", "&ledger_id=" + e.Ledger(t, "2L").String()} {
		after := e.splitAt(t, "2026-01-31", ledger)
		tot := after["totals"].(map[string]any)
		if got, want := splitSums(t, after), fmt.Sprintf("%s %s %s 0.00 EUR | %s %s 0.00 EUR", amount(t, tot, "liability"), amount(t, tot, "current"),
			amount(t, tot, "non_current"), amount(t, tot, "liability"), amount(t, tot, "liability")); got != want {
			t.Errorf("reconciled in %q: got %s, want %s", ledger, got, want)
		}
	}

	// A month later, February's interest is not posted yet and the
	// payment of 1 February not invoiced: the difference names them.
	interest2, _ := e.lineAmounts(t, id, 2, 2)
	march := e.splitAt(t, "2026-02-28", "")
	rec := march["reconciliation"].(map[string]any)
	if got, want := amount(t, march["totals"].(map[string]any), "interest_not_posted")+" "+amount(t, rec, "difference"), minor(interest2)+" 1000.00 EUR"; got != want {
		t.Errorf("a month later: got %s, want %s", got, want)
	}
}

// minorOf is the EUR amount field of m in minor units.
func minorOf(t *testing.T, m map[string]any, field string) money.Minor {
	t.Helper()
	a, _ := m[field].(map[string]any)
	s, _ := a["amount"].(string)
	v, err := money.ParseDecimal(s, 2)
	if err != nil {
		t.Fatalf("%s: got %v, want an amount: %v", field, m[field], err)
	}
	return v
}

// TestLiabilitySplitEmpty (V103): before any contract commences there is
// no line and every total is zero.
func TestLiabilitySplitEmpty(t *testing.T) {
	e := setup(t)
	e.active(t, office)
	got := e.splitAt(t, "2025-12-31", "")
	if items := rows(t, got, "items"); len(items) != 0 {
		t.Errorf("items: got %v, want none", items)
	}
	if s, want := splitSums(t, got), "0.00 EUR 0.00 EUR 0.00 EUR 0.00 EUR | 0.00 EUR 0.00 EUR 0.00 EUR"; s != want {
		t.Errorf("got %s, want %s", s, want)
	}
}

// TestLiabilitySplitRefusals (V103): a company the caller may not act
// in, one without a lease liability account, a ledger the company does
// not keep, and totals beyond an amount are refused.
func TestLiabilitySplitRefusals(t *testing.T) {
	e := setup(t)
	q := func(le uuid.UUID, extra string) string {
		return split + "?legal_entity_id=" + le.String() + "&key_date=2026-01-31" + extra
	}
	e.Problem(422, "request.reference_not_found", "GET", q(uuid.New(), ""), "", "")
	e.Problem(422, "ledger.ledger_not_kept", "GET", q(e.DE, "&ledger_id="+uuid.NewString()), "", "")
	b := bare(t)
	b.Problem(422, "leases.no_lease_accounts", "GET", q(b.DE, ""), "", "")
	for range 2 {
		id := e.active(t, office)
		pgtest.Exec(t, `UPDATE leases.schedule_line SET interest = interest + 5000000000000000000, closing_liability = closing_liability + 5000000000000000000
			WHERE tenant_id = $1 AND contract_id = $2 AND line_no = 1`, e.Tenant.ID, id)
	}
	e.Problem(422, "leases.amount_too_large", "GET", q(e.DE, ""), "", "")
}

// TestLiabilitySplitTooLarge (V103): a company with more active contracts
// commenced by the key date than the bound is refused, naming it.
func TestLiabilitySplitTooLarge(t *testing.T) {
	e := setup(t)
	e.active(t, office)
	e.active(t, yearly)
	h := endpoints(t)
	h.MaxRunContracts = 1
	err := e.inRequest(t, func(ctx context.Context) error {
		_, err := h.LiabilitySplit(ctx, e.DE, nil, time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC))
		return err
	})
	if p := problem.From(err); p.Code != "leases.split_too_large" || !strings.Contains(p.Detail, "more than 1 active") {
		t.Errorf("got %v, want leases.split_too_large naming the bound", err)
	}
}
