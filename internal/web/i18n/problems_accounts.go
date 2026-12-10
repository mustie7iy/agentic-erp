package i18n

// MasterProblems are the codes the master data screens (batch 117, lane
// masterdata) explain in their own words, looked up before Problems:
// what createExchangeRate refuses a rate for.
var MasterProblems = map[string]Key{
	"ledger.exchange_rate_exists": MasterProblemRateExists,
	"ledger.invalid_rate":         MasterProblemInvalidRate,
	"ledger.same_currency":        MasterProblemSameCurrency,
	"ledger.unknown_currency":     MasterProblemUnknownCurrency,
	"ledger.unknown_rate_type":    MasterProblemUnknownRateType,
}
