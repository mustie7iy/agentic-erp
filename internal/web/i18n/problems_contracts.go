package i18n

// ContractProblems are the codes the purchasing contracts' screens (batch
// 118, lane contracts) explain in their own words, looked up before
// Problems: what createContract answers about the form, what
// releaseContract and terminateContract answer about the contract, and
// what callOffScheduleLine answers about the agreement and the line.
var ContractProblems = map[string]Key{
	"procurement.invalid_status":                 ContractProblemStatus,
	"request.version_mismatch":                   ContractProblemVersion,
	"procurement.invalid_validity":               ContractProblemValidity,
	"procurement.supplier_not_usable":            ContractProblemSupplier,
	"procurement.unknown_currency":               ContractProblemCurrency,
	"procurement.unknown_unit":                   ContractProblemUnit,
	"procurement.duplicate_material_key":         ContractProblemDuplicateKey,
	"procurement.invalid_amount":                 ContractProblemAmount,
	"procurement.account_not_postable":           ContractProblemAccount,
	"procurement.legal_entity_not_active":        ContractProblemCompany,
	"procurement.schedule_line_called_off":       ContractProblemCalledOff,
	"procurement.not_a_scheduling_agreement":     ContractProblemNotScheduling,
	"procurement.agreement_not_valid":            ContractProblemNotValid,
	"procurement.contract_renewed":               ContractProblemRenewed,
	"procurement.invalid_quantity":               ScheduleLineProblemQuantity,
	"procurement.schedule_line_outside_validity": ScheduleLineProblemValidity,
	"procurement.schedule_line_deleted":          ScheduleLineProblemDeleted,
	"procurement.amount_too_large":               ScheduleLineProblemTooLarge,
	"procurement.invalid_contract_item":          ContractProblemItem,
	"procurement.invalid_renewal":                ContractProblemRenewal,
	"procurement.currency_mismatch":              ContractProblemMismatch,
	"procurement.invalid_item_no":                ContractProblemItemNo,
}
