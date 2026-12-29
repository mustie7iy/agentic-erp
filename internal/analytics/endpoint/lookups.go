package endpoint

import (
	"context"
	"fmt"
	"slices"

	"github.com/mustie7iy/agentic-erp/internal/analytics"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/lookup"
)

// LookupMetrics is the metrics of the governed model of the active
// configuration that the caller may read (ADR-0087 As built, lane lkk):
// a metric's name as the code, its label as the name. A metric is listed
// only when the caller may use every permission a query of it alone
// reads its data with (Permissions: its datasets', the organization's
// and those of the names it shows), which is what refuses the query
// otherwise; a permission held but barred by a segregation-of-duties
// rule is not usable (authz.Effective). So the list names no metric of
// data its reader cannot see, and is empty for a person who reads none.
// The model is the tenant's, not a company's. Whether a form takes a
// metric (a forecast refuses a ratio) is that form's rule, not the
// list's.
func (e *Endpoints) LookupMetrics(ctx context.Context, q lookup.Query) ([]lookup.Entry, error) {
	// The active version's document, read here and not through model: a
	// pick list is never read under a past version, so it cannot refuse
	// one (config.unknown_version).
	doc, version, err := e.Configs.Document(ctx)
	if err != nil {
		return nil, err
	}
	m, err := modelOf(doc, version)
	if err != nil {
		return nil, err
	}
	usable, _, err := authz.Effective(ctx)
	if err != nil {
		return nil, fmt.Errorf("analytics: metrics the caller may read: %w", err)
	}
	all := []lookup.Entry{}
	for _, metric := range m.Metrics {
		needed := e.Permissions(m, analytics.Query{Measures: []string{metric.Name}})
		if !slices.ContainsFunc(needed, func(p string) bool { return !slices.Contains(usable, p) }) {
			all = append(all, lookup.Entry{Code: metric.Name, Name: metric.Label})
		}
	}
	return lookup.Page(all, q), nil
}
