package config

import (
	"slices"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/currency"
)

// TestCreditLossAccounts (V020 slice 2): a company naming neither credit
// loss account posts no run and validates; one naming both, an asset and
// an expense of its chart, posts; naming one alone, an account not in the
// chart, of the wrong type or a reconciliation account is refused at its
// own field; a change of either is posting-related.
func TestCreditLossAccounts(t *testing.T) {
	with := func(t *testing.T, allowance, expense string) *Config {
		t.Helper()
		c := fixture(t)
		co := c.Company("1000")
		co.ChartOfAccounts = append(co.ChartOfAccounts, Account{Number: "129000", Name: "Allowance for expected credit losses", Type: Asset},
			Account{Number: "655000", Name: "Impairment losses on receivables", Type: Expense},
			Account{Number: "121000", Name: "Trade receivables", Type: Asset, CustomerReconciliation: true})
		co.AccountDetermination.CreditLossAllowance, co.AccountDetermination.CreditLossExpense = allowance, expense
		return c
	}
	none := with(t, "", "")
	if fs := Validate(none, currency.Seeded()); HasErrors(fs) {
		t.Fatalf("no credit loss accounts: got %v, want no errors", fs)
	}
	if none.Company("1000").AccountDetermination.PostsCreditLosses() {
		t.Error("no credit loss accounts: got posting, want none")
	}
	both := with(t, "129000", "655000")
	if fs := Validate(both, currency.Seeded()); HasErrors(fs) {
		t.Fatalf("both accounts: got %v, want no errors", fs)
	}
	if !both.Company("1000").AccountDetermination.PostsCreditLosses() {
		t.Error("both accounts: got no posting, want posting")
	}
	const p = "companies[1000].account_determination."
	cases := []struct {
		name, allowance, expense, path, message string
	}{
		{"the allowance alone", "129000", "", p + "credit_loss_expense", "is required"},
		{"the expense alone", "", "655000", p + "credit_loss_allowance", "is required"},
		{"an allowance not in the chart", "129999", "655000", p + "credit_loss_allowance", "not in the chart"},
		{"an allowance that is an expense", "655000", "655000", p + "credit_loss_allowance", "expected asset"},
		{"an expense that is an asset", "129000", "129000", p + "credit_loss_expense", "expected expense"},
		{"the customers' reconciliation account", "121000", "655000", p + "credit_loss_allowance", "reconciliation account"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fs := Validate(with(t, tc.allowance, tc.expense), currency.Seeded())
			if !slices.ContainsFunc(fs, func(f Finding) bool {
				return f.Severity == SevError && f.Path == tc.path && strings.Contains(f.Message, tc.message)
			}) {
				t.Errorf("findings: got %v, want an error at %s saying %q", fs, tc.path, tc.message)
			}
		})
	}
	diffs, _ := Diff(none, both) // Diff never fails
	for _, d := range diffs {
		if d.Tier != TierPostingRelated {
			t.Errorf("tier of %s: got %v, want %v", d.Path, d.Tier, TierPostingRelated)
		}
	}
	if len(diffs) != 2 {
		t.Errorf("changes: got %d, want the two accounts", len(diffs))
	}
}
