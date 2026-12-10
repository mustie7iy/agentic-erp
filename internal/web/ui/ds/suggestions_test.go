package ds

import (
	"strings"
	"testing"
)

// TestSuggestions: the list carries the id an input names and each value
// with what is shown beside it, escaped.
func TestSuggestions(t *testing.T) {
	s := Suggestions{ID: "accounts", Options: []Option{{Value: "520000", Label: Raw("520000 <Office>")}}}
	got := html(t, locale(t), s)
	if !strings.Contains(got, `<datalist translate="no" id="accounts"><option value="520000">520000 &lt;Office&gt;</option></datalist>`) {
		t.Errorf("got %s", got)
	}
	cancelledRefused(t, s)
}
