package i18n

import "maps"

// POIssueProblems are the problem codes an intercompany order's goods
// issue explains in its own words (lane scrpur; ADR-0052 §8): the stock
// transport orders' for stock, batches and serial numbers, and its own.
var POIssueProblems = func() map[string]Key {
	out := maps.Clone(StockOrderProblems)
	maps.Copy(out, map[string]Key{
		"procurement.invalid_status":      POIssueProblemStatus,
		"procurement.not_intercompany":    POIssueProblemNotIntercompany,
		"procurement.intercompany_issued": POIssueProblemIssued,
		"procurement.issue_items":         POIssueProblemItems,
		"inventory.batch_expired":         POIssueProblemExpired,
		"ledger.period_not_open":          POIssueProblemPeriod,
		"ledger.no_exchange_rate":         POIssueProblemRate,
	})
	return out
}()
