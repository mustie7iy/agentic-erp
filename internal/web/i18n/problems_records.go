package i18n

// RecordsProblems are the codes the records' screens (batch 135, lane
// records) explain in their own words, looked up before Problems: what
// getRetentionStatus, createLegalHold, releaseLegalHold,
// createArchivingRun and getArchivingRunFile refuse.
var RecordsProblems = map[string]Key{
	"config.not_bootstrapped":         RecordsProblemNoConfig,
	"records.all_companies_required":  RecordsProblemAllCompanies,
	"records.legal_hold":              RecordsProblemHeld,
	"records.legal_hold_released":     RecordsProblemReleased,
	"records.year_not_closed":         RecordsProblemNotClosed,
	"records.year_not_past_retention": RecordsProblemNotPast,
	"records.archive_changed":         RecordsProblemChanged,
	"records.archive_in_parts":        RecordsProblemInParts,
	"records.archive_not_completed":   RecordsProblemNotCompleted,
	"request.version_mismatch":        RecordsProblemVersion,
}
