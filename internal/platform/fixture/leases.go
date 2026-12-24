package fixture

import "github.com/mustie7iy/agentic-erp/internal/config"

// LeaseAccounts gives company 2000 the right-of-use asset (160000) and
// lease liability (260000) accounts in its chart and account
// determination, so a lease contract can be activated (ADR-0073), and,
// when run, the lease run's: interest expense (672000), depreciation
// expense (673000) and accumulated depreciation (161000), and a
// modification's gain (471000) and loss (674000) (ADR-0073 §12).
func LeaseAccounts(doc *config.Config, run bool) {
	de := doc.Company("2000")
	de.ChartOfAccounts = append(de.ChartOfAccounts, config.Account{Number: "160000", Name: "Right-of-use assets", Type: config.Asset},
		config.Account{Number: "260000", Name: "Lease liabilities", Type: config.Liability})
	de.AccountDetermination.RightOfUseAsset, de.AccountDetermination.LeaseLiability = "160000", "260000"
	if !run {
		return
	}
	de.ChartOfAccounts = append(de.ChartOfAccounts, config.Account{Number: "161000", Name: "Accumulated depreciation, right-of-use", Type: config.Asset},
		config.Account{Number: "672000", Name: "Lease interest", Type: config.Expense},
		config.Account{Number: "673000", Name: "Depreciation of right-of-use assets", Type: config.Expense},
		config.Account{Number: "471000", Name: "Gains on lease modifications", Type: config.Revenue},
		config.Account{Number: "674000", Name: "Losses on lease modifications", Type: config.Expense})
	ad := &de.AccountDetermination
	ad.LeaseInterest, ad.RightOfUseDepreciation, ad.RightOfUseAccumulatedDepreciation = "672000", "673000", "161000"
	ad.LeaseModificationGain, ad.LeaseModificationLoss = "471000", "674000"
}
