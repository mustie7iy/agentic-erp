package i18n

// DunMailRecipientProblems are the codes the dunning e-mail addresses'
// screens (lane scrdun, V071) explain in their own words, looked up
// before Problems: an address that is none, a customer that has one in
// the company already, and a version that moved in an address's words. A
// run's send is explained by CollectionProblems, with the run's own.
var DunMailRecipientProblems = map[string]Key{
	"request.version_mismatch":     DunMailProblemVersion,
	"collections.invalid_email":    DunMailProblemInvalidEmail,
	"collections.recipient_exists": DunMailProblemRecipientExists,
}
