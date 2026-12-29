package consolidation

import (
	"context"
	"fmt"

	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/lookup"
)

// LookupOfParent makes a pick list kept per company one kept per
// consolidation group (ADR-0087 As built, lane lkk): the list of the
// group's parent, whose fiscal calendar a run of the group follows
// (ADR-0059 §4a). The composition root gives it the ledger's years and
// regular periods in the leading ledger, which targetOf checks a run's
// period against, so a form offers the years and periods a run can
// name. The group is the query's (lookup.Query.Group): one the active
// document does not have, and one whose parent and members the caller
// may not all act in, are refused alike (lookup.NoGroup), as a group
// read answers both with one 404 (groupUnknown).
func (e *Endpoints) LookupOfParent(ofCompany lookup.Provider) lookup.Provider {
	return func(ctx context.Context, q lookup.Query) ([]lookup.Entry, error) {
		if q.Group == "" {
			return nil, lookup.NeedsGroup()
		}
		doc, _, err := e.Settings.Document(ctx)
		if err != nil {
			return nil, fmt.Errorf("consolidation: pick list of group %s: %w", q.Group, err)
		}
		companies, err := e.companiesByCode(ctx)
		if err != nil {
			return nil, fmt.Errorf("consolidation: pick list of group %s: companies: %w", q.Group, err)
		}
		access, err := authz.Companies(ctx)
		if err != nil {
			return nil, fmt.Errorf("consolidation: pick list of group %s: company access: %w", q.Group, err)
		}
		g := doc.Consolidation.Group(q.Group)
		if g == nil || !visible(*g, companies, access) {
			return nil, lookup.NoGroup()
		}
		q.Company = companies[g.Parent].ID.String()
		return ofCompany(ctx, q)
	}
}
