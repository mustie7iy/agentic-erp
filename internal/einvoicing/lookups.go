package einvoicing

import (
	"context"

	"github.com/mustie7iy/agentic-erp/internal/platform/lookup"
)

// CreditNoteReasons is the pick list of the reason codes a UAE tax credit
// note may name (CreditReasons, BTAE-03; ADR-0087 §4): the fixed list the
// render checks a credit note's reason against, the same for every tenant
// and company, so the query's company changes nothing. PINT AE gives the
// codes no names this context holds, so an entry's name is its code; the
// reason in words is the caller's own (CreditNoteReason.text).
func CreditNoteReasons(_ context.Context, q lookup.Query) ([]lookup.Entry, error) {
	all := make([]lookup.Entry, len(CreditReasons))
	for i, code := range CreditReasons {
		all[i] = lookup.Entry{Code: code, Name: code}
	}
	return lookup.Page(all, q), nil
}
