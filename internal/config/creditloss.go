package config

// creditLossAccounts checks the accounts a credit loss run posts to
// (ADR-0063 As built V020): a company naming neither posts no run; one
// naming either names both, the allowance an asset account and the
// impairment loss an expense account of its chart, neither a
// reconciliation account.
func (v *validator) creditLossAccounts(p string, co *Company) {
	ad := co.AccountDetermination
	if !ad.PostsCreditLosses() && ad.CreditLossExpense == "" {
		return
	}
	p += ".account_determination."
	v.account(p+"credit_loss_allowance", co, ad.CreditLossAllowance, Asset, false)
	v.account(p+"credit_loss_expense", co, ad.CreditLossExpense, Expense, false)
}

// PostsCreditLosses says whether the company posts its credit loss runs
// (V020): it names the allowance account, and then the expense account
// too (validator.creditLossAccounts).
func (ad AccountDetermination) PostsCreditLosses() bool {
	return ad.CreditLossAllowance != ""
}
