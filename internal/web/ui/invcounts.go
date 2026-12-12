package ui

// Physical inventory: the count documents, the counts due, a new count,
// and a count document with its counts, recounts and the posting of its
// differences (batch 120, lane invcounts; ADR-0082, ADR-0085): the lane's
// views, each a Go function that fills a ds page template inside Screen
// (README.md). The texts are the i18n keys that begin with InvCount.
// Count… is the bank statements' (bank.go).

// CountsPath is the count documents' list, CountsDuePath the counts due,
// NewCountPath the form of a new count document.
const (
	CountsPath    = "/counts"
	CountsDuePath = CountsPath + "/due"
	NewCountPath  = CountsPath + "/new"
)

// CountPath is a count document's page: an approval of an inventory
// difference links its document to it.
func CountPath(id string) string { return CountsPath + "/" + id }
