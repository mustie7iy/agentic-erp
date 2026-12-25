package i18n

// ValuationProblems are the codes the valuation screens (batch 120, lane
// valuation) explain in their own words, looked up before Problems: what
// createMaterialValuation, updateMaterialValuation and changeMaterialPrice
// refuse a material's valuation, its class or its price for, and what the
// write-down to net realisable value refuses (V373, lane scr147).
var ValuationProblems = map[string]Key{
	"inventory.valuation_exists":           ValuationProblemExists,
	"inventory.material_not_stocked":       ValuationProblemNotStocked,
	"inventory.material_invalid":           ValuationProblemMaterial,
	"inventory.plant_not_extended":         ValuationProblemNotExtended,
	"inventory.plant_invalid":              ValuationProblemPlant,
	"inventory.stock_without_valuation":    ValuationProblemStockFirst,
	"inventory.unknown_valuation_class":    ValuationProblemClass,
	"inventory.unknown_price_control":      ValuationProblemControl,
	"inventory.invalid_price":              ValuationProblemPrice,
	"inventory.currency_mismatch":          ValuationProblemCurrency,
	"inventory.nothing_to_change":          ValuationProblemNothing,
	"inventory.valuation_class_with_stock": ValuationProblemClassStock,
	"inventory.no_inventory_account":       ValuationProblemAccount,
	"inventory.amount_too_large":           ValuationProblemTooLarge,
	"ledger.period_not_open":               ValuationProblemPeriod,
	"request.version_mismatch":             ValuationProblemVersion,
	"request.invalid_amount":               ValuationProblemAmount,
	"config.no_number_range":               ValuationProblemNumberRange,
	"inventory.nrv_load_invalid":           NRVProblemInvalid,
	"inventory.nrv_key_date_invalid":       WriteDownProblemKeyDate,
	"inventory.nrv_run_not_computed":       WriteDownProblemNotComputed,
	"inventory.nrv_run_out_of_order":       WriteDownProblemOrder,
	"inventory.nrv_run_posted_meanwhile":   WriteDownProblemMeanwhile,
}
