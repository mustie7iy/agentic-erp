package i18n

// SettleProblems are the codes the settlement screens (batch 121, lane
// settlements) explain in their own words, looked up before Problems:
// what settleInternalOrder, reverseInternalOrderSettlement,
// startInternalOrderSettlementRun, previewInternalOrderSettlementRun and
// reverseInternalOrderSettlementRun answer, and the refusals a run or a
// preview records for one order (the single settlement's codes). The
// ledger's codes a settlement's entry meets where the journal's words fit
// it are the journal's (EntryProblems), never copied.
var SettleProblems = map[string]Key{
	"controlling.internal_order_closed":             SettleProblemOrderClosed,
	"controlling.internal_order_not_released":       SettleProblemNotReleased,
	"controlling.period_not_regular":                SettleProblemPeriodNotRegular,
	"controlling.settlement_period_before_last":     SettleProblemBeforeLast,
	"controlling.settlement_receiver_not_valid":     SettleProblemReceiverNotValid,
	"controlling.settlement_rule_missing":           SettleProblemRuleMissing,
	"controlling.settlement_not_latest":             SettleProblemNotLatest,
	"controlling.settlement_reversed":               SettleProblemReversed,
	"controlling.settlement_run_in_progress":        SettleProblemRunInProgress,
	"controlling.settlement_run_orders_invalid":     SettleProblemRunOrders,
	"controlling.settlement_run_not_completed":      SettleProblemRunNotCompleted,
	"controlling.settlement_run_nothing_to_reverse": SettleProblemRunNothing,
	"controlling.settlement_run_reversed":           SettleProblemRunReversed,
	"request.version_mismatch":                      SettleProblemVersion,
	"ledger.period_not_open":                        SettleProblemPeriodNotOpen,
	"ledger.no_fiscal_period":                       SettleProblemNoFiscalPeriod,
	"ledger.cost_center_invalid":                    SettleProblemCenterInvalid,
	"ledger.account_not_postable":                   ProblemAccountNotPostable,
	"ledger.amount_too_large":                       ProblemAmountTooLarge,
	"ledger.already_reversed":                       ProblemAlreadyReversed,
	"ledger.entry_cleared":                          ProblemEntryCleared,
	"ledger.legal_entity_not_active":                ProblemEntryCompany,
	"config.no_number_range":                        ProblemNoNumberRange,
}
