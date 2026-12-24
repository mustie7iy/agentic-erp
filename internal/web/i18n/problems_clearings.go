package i18n

// ClearingProblems are the codes the clearing screens and the recurring
// entries (batch 117, lane clearing) explain in their own words, looked up
// before Problems: what createClearing answers about the items chosen, and
// what parkFromEntryTemplate and retireEntryTemplate answer about the
// template.
var ClearingProblems = map[string]Key{
	"ledger.clearing_not_balanced":          ClearingProblemNotBalanced,
	"ledger.clearing_before_item":           ClearingProblemBeforeItem,
	"ledger.mixed_items":                    ClearingProblemMixed,
	"ledger.item_already_cleared":           ClearingProblemAlreadyCleared,
	"ledger.item_reserved":                  ClearingProblemReserved,
	"ledger.special_gl_item":                ClearingProblemSpecial,
	"ledger.entry_reversed":                 ClearingProblemReversed,
	"ledger.not_an_open_item":               ClearingProblemNotOpen,
	"receivables.relieved_invoice_clearing": ClearingProblemRelieved,
	"ledger.template_retired":               ClearingProblemTemplateRetired,
	"ledger.template_name_taken":            EntryTemplateNameTaken,
	"ledger.not_template_owner":             ClearingProblemNotOwner,
	"request.version_mismatch":              ClearingProblemVersion,
}
