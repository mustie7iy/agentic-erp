package i18n

// CollRecProblems are the codes the collector's records' screens (lane
// scrcoll) explain in their own words, looked up before Problems: an
// assignment's, a contact's, a promise's and a block's, and a version that
// moved in a record's words.
var CollRecProblems = map[string]Key{
	"request.version_mismatch":              CollRecProblemVersion,
	"collections.customer_assigned":         CollRecProblemAssigned,
	"collections.assignment_removed":        CollRecProblemAssignmentRemoved,
	"collections.collector_invalid":         CollRecProblemCollectorInvalid,
	"collections.block_released":            CollRecProblemBlockReleased,
	"collections.invalid_block_end":         CollRecProblemBlockEnd,
	"collections.item_not_open":             CollRecProblemItemNotOpen,
	"collections.promise_exists":            CollRecProblemPromiseExists,
	"collections.invalid_promised_date":     CollRecProblemPromisedDate,
	"collections.invalid_promised_amount":   CollRecProblemPromisedAmount,
	"collections.currency_mismatch":         CollRecProblemCurrency,
	"collections.invalid_contact_time":      CollRecProblemContactTime,
	"collections.invalid_resubmission_date": CollRecProblemResubmission,
	"collections.unknown_outcome":           CollRecProblemUnknownOutcome,
	"collections.dispute_exists":            CollRecProblemDisputeExists,
	"collections.assignee_invalid":          CollRecProblemAssigneeInvalid,
	"collections.invalid_disputed_amount":   CollRecProblemDisputedAmount,
	"collections.nothing_to_change":         CollRecProblemNothingToChange,
	"collections.dispute_closed":            CollRecProblemDisputeClosed,
	"collections.amount_too_large":          CollRecProblemTooLarge,
	"collections.outcome_retired":           CollRecProblemOutcomeRetired,
}
