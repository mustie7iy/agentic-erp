package i18n

// CollectionProblems are the codes the collections screens (batch 119,
// lane collections) explain in their own words, looked up before
// Problems: the collections codes of the worklist, a dunning run's start,
// confirmation and cancellation, and a dispute case's resolution and
// closing, and a version that moved in a run's or a case's words.
var CollectionProblems = map[string]Key{
	"request.version_mismatch":             CollectionProblemVersion,
	"collections.invalid_key_date":         CollectionProblemKeyDate,
	"collections.amount_too_large":         CollectionProblemTooLarge,
	"collections.no_dunning_levels":        CollectionProblemNoLevels,
	"collections.run_too_large":            CollectionProblemRunTooLarge,
	"collections.invalid_status":           CollectionProblemInvalidStatus,
	"collections.no_charge_account":        CollectionProblemNoChargeAccount,
	"collections.proposal_stale":           CollectionProblemStale,
	"collections.run_superseded":           CollectionProblemSuperseded,
	"collections.dispute_closed":           CollectionProblemDisputeClosed,
	"collections.currency_mismatch":        CollectionProblemCurrency,
	"collections.dunning_charge_write_off": CollectionProblemChargeWriteOff,
	"collections.invalid_accepted_amount":  CollectionProblemAccepted,
	"collections.no_invoice":               CollectionProblemNoInvoice,
	"collections.no_write_off_account":     CollectionProblemNoWriteOff,
	"collections.unknown_item":             CollectionProblemUnknownItem,
	// A case opened from a short payment (V078, batch 142's screens).
	"collections.no_short_payment":     ShortDisputeProblemNone,
	"collections.too_many_short_items": ShortDisputeProblemMany,
	"collections.dispute_exists":       ShortDisputeProblemExists,
	// A confirmed run's send (V071, lane scrdun).
	"collections.no_mail_server": DunMailProblemNoMailServer,
}
