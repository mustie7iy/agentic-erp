package inventory

import "testing"

// SetMaxABCLines lowers the most materials an ABC analysis lists for the
// test, restoring it after.
func SetMaxABCLines(tb testing.TB, n int) {
	tb.Helper()
	old := maxABCLines
	maxABCLines = n
	tb.Cleanup(func() { maxABCLines = old })
}

// SetMaxCountItems lowers the most items a count document has for the
// test, restoring it after.
func SetMaxCountItems(tb testing.TB, n int) {
	tb.Helper()
	old := maxCountItems
	maxCountItems = n
	tb.Cleanup(func() { maxCountItems = old })
}
